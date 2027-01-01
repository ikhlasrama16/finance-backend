package notification

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"finance-monitor/backend/internal/category"
	"finance-monitor/backend/internal/parser"
	"finance-monitor/backend/internal/rule"
	"finance-monitor/backend/internal/transaction"
)

func (s *Service) process(ctx context.Context, raw Notification) (IngestionResult, error) {
	input := parser.Input{SourceApp: raw.SourceApp, Text: raw.Body}
	if raw.Title != nil {
		input.Title = *raw.Title
	}
	parsed, parserName, err := s.parse(ctx, input)
	if err != nil {
		return s.failed(ctx, raw, "parser error", parserName)
	}
	if (parsed == nil || (!parsed.Ignore && strings.TrimSpace(parsed.Merchant) == "" && strings.TrimSpace(parsed.Description) == "")) && s.aiParser != nil {
		if aiResult, aiErr := s.aiParser.ParseNotification(ctx, input); aiErr == nil && aiResult != nil && !aiResult.Ignore && aiResult.Amount > 0 {
			parsed = mergeAIFallbackResult(parsed, aiResult)
			parserName = "ai_parser"
		}
	}
	if parsed == nil {
		return s.failed(ctx, raw, "notification format not recognized", parserName)
	}
	if parsed.Ignore {
		if err := s.repository.MarkIgnored(ctx, raw.ID, parserName); err != nil {
			return IngestionResult{}, err
		}
		return IngestionResult{RawNotificationID: raw.ID, Status: "ignored", Reason: "notification ignored (supporting/promo/non-transaction)"}, nil
	}
	if parsed.ParseStatus == "FAILED" || parsed.ParseStatus == "UNRESOLVED" {
		return s.failed(ctx, raw, "required transaction information missing", parserName)
	}
	if err := s.applyCategoryRule(ctx, parsed); err != nil {
		return s.failed(ctx, raw, "category rule evaluation failed", parserName)
	}

	parsedInput, err := s.resolve(ctx, raw, parsed)
	if err != nil {
		return s.failed(ctx, raw, err.Error(), parserName)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return IngestionResult{}, fmt.Errorf("begin notification transaction: %w", err)
	}
	defer tx.Rollback(ctx)
	created, err := s.transactionRepository.CreateParsed(ctx, tx, parsedInput)
	if err != nil {
		return IngestionResult{}, err
	}
	if err := s.repository.MarkParsed(ctx, tx, raw.ID, created.ID, parserName); err != nil {
		return IngestionResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return IngestionResult{}, fmt.Errorf("commit notification transaction: %w", err)
	}
	accountName := parsed.SourceAccountName
	if accountName == "" {
		accountName = parsed.DestinationAccountName
	}
	return IngestionResult{
		RawNotificationID: raw.ID,
		Status:            "parsed",
		TransactionID:     &created.ID,
		Amount:            parsed.Amount,
		Type:              parsed.Type,
		Merchant:          parsed.Merchant,
		Account:           accountName,
		Description:       parsed.Description,
	}, nil
}

func mergeAIFallbackResult(deterministic, aiResult *parser.Result) *parser.Result {
	if deterministic == nil {
		return aiResult
	}
	// Deterministic account detection is authoritative. AI may enrich an
	// incomplete parse, but an acquirer mentioned in receipt text must not
	// replace the account resolved from the source app.
	if aiResult.Type == "" {
		aiResult.Type = deterministic.Type
	}
	if aiResult.Type == "income" {
		if deterministic.DestinationAccountName != "" {
			aiResult.DestinationAccountName = deterministic.DestinationAccountName
		} else if deterministic.SourceAccountName != "" {
			aiResult.DestinationAccountName = deterministic.SourceAccountName
			aiResult.SourceAccountName = ""
		}
		return aiResult
	}
	if aiResult.Type == "expense" {
		if deterministic.SourceAccountName != "" {
			aiResult.SourceAccountName = deterministic.SourceAccountName
		} else if deterministic.DestinationAccountName != "" {
			aiResult.SourceAccountName = deterministic.DestinationAccountName
			aiResult.DestinationAccountName = ""
		}
		return aiResult
	}
	if deterministic.SourceAccountName != "" {
		aiResult.SourceAccountName = deterministic.SourceAccountName
	}
	if deterministic.DestinationAccountName != "" {
		aiResult.DestinationAccountName = deterministic.DestinationAccountName
	}
	return aiResult
}

func (s *Service) failed(ctx context.Context, raw Notification, reason, parserName string) (IngestionResult, error) {
	if err := s.repository.MarkFailed(ctx, raw.ID, reason, parserName); err != nil {
		return IngestionResult{}, err
	}
	return IngestionResult{RawNotificationID: raw.ID, Status: "failed", Reason: reason}, nil
}

func (s *Service) parse(ctx context.Context, input parser.Input) (*parser.Result, string, error) {
	if s.ruleRepository == nil {
		result, err := parser.Parse(input)
		return result, "parser", err
	}
	rules, err := s.ruleRepository.ListActiveParserRules(ctx)
	if err != nil {
		return nil, "rule", err
	}
	result, err := parser.NewRegistry().ParseWithRules(input, func(value parser.Input) (*parser.Result, bool, error) {
		matched := rule.FirstParserRule(rules, value.SourceApp, strings.Join([]string{value.Title, value.Text}, " "))
		if matched == nil {
			return nil, false, nil
		}
		if strings.EqualFold(matched.Action, "IGNORE") {
			return &parser.Result{Ignore: true, ParseStatus: "IGNORED", Confidence: matched.Confidence}, true, nil
		}
		if !strings.EqualFold(matched.Action, "PARSE") || matched.TransactionType == nil {
			return nil, false, nil
		}
		amount, ok := parser.ExtractBestAmount(strings.Join([]string{value.Title, value.Text}, " "))
		if !ok {
			return nil, false, nil
		}
		typ := strings.ToLower(strings.TrimSpace(*matched.TransactionType))
		if typ != "income" && typ != "expense" && typ != "transfer" {
			return nil, false, nil
		}
		parsedResult := &parser.Result{Type: typ, Amount: amount, ParseStatus: "RULE", Confidence: matched.Confidence, CategoryID: matched.CategoryID}
		if matched.Merchant != nil {
			parsedResult.Merchant = *matched.Merchant
		}
		return parsedResult, true, nil
	})
	if err != nil {
		return nil, "rule", err
	}
	if result != nil && (result.ParseStatus == "RULE" || result.ParseStatus == "IGNORED") {
		return result, "rule", nil
	}
	return result, "parser", nil
}

func (s *Service) applyCategoryRule(ctx context.Context, result *parser.Result) error {
	// Category rules are merchant-spending rules. Applying one to income can
	// replace the parser's income category with an expense category when the
	// sender name happens to match a previously learned merchant rule.
	if result.Type != "expense" {
		return nil
	}

	// 1, 2, 3: Check category rules (explicit, deterministic, and merchant memory)
	if s.ruleRepository != nil {
		rules, err := s.ruleRepository.ListActiveCategoryRules(ctx)
		if err == nil && len(rules) > 0 {
			haystack := strings.Join([]string{result.Merchant, result.Description, result.SourceAccountName}, " ")
			if matched := rule.FirstCategoryRule(rules, haystack); matched != nil {
				result.CategoryID = &matched.CategoryID
				result.CategoryName = ""
				return nil
			}
		}
	}

	if result.CategoryID != nil {
		return nil
	}

	// 4. AI Classifier Fallback
	merchant := strings.TrimSpace(result.Merchant)
	if s.classifier == nil || merchant == "" || s.categoryRepository == nil {
		return nil
	}

	categories, err := s.categoryRepository.ListByType(ctx, result.Type)
	if err != nil || len(categories) == 0 {
		return nil
	}

	allowedNames := make([]string, len(categories))
	categoryMap := make(map[string]category.Category)
	for i, cat := range categories {
		allowedNames[i] = cat.Name
		categoryMap[strings.ToLower(cat.Name)] = cat
	}

	res, err := s.classifier.Classify(ctx, category.ClassifyInput{
		Type:              result.Type,
		Merchant:          merchant,
		Description:       result.Description,
		Amount:            result.Amount,
		AllowedCategories: allowedNames,
	})
	if err != nil {
		// AI failure must never cause transaction ingestion to fail
		return nil
	}

	if res != nil && res.Confidence >= 0.85 {
		if cat, ok := categoryMap[strings.ToLower(res.Category)]; ok {
			result.CategoryID = &cat.ID
			result.CategoryName = cat.Name
		}
	}

	return nil
}

func (s *Service) resolve(ctx context.Context, raw Notification, result *parser.Result) (transaction.CreateParsedInput, error) {
	if result.Amount <= 0 {
		return transaction.CreateParsedInput{}, errors.New("parsed amount must be greater than zero")
	}
	input := transaction.CreateParsedInput{Type: result.Type, Amount: result.Amount, OccurredAt: raw.ReceivedAt.Format("2006-01-02T15:04:05Z07:00"), RawNotificationID: raw.ID, ParseStatus: result.ParseStatus, Confidence: result.Confidence}
	if input.ParseStatus == "" {
		input.ParseStatus = "NEEDS_REVIEW"
	}
	if strings.TrimSpace(result.Description) != "" {
		input.Description = stringPointer(result.Description)
	}
	if strings.TrimSpace(result.Merchant) != "" {
		input.Merchant = stringPointer(result.Merchant)
	}

	if result.Type == "income" || result.Type == "expense" {
		accountName := result.SourceAccountName
		if result.Type == "income" {
			accountName = result.DestinationAccountName
			input.DestinationAccountID = accountID(ctx, s.accountRepository, result.DestinationAccountName)
		} else {
			input.SourceAccountID = accountID(ctx, s.accountRepository, result.SourceAccountName)
		}
		if (result.Type == "income" && input.DestinationAccountID == nil) || (result.Type == "expense" && input.SourceAccountID == nil) {
			return transaction.CreateParsedInput{}, fmt.Errorf("account not found: %s", strings.TrimSpace(accountName))
		}
		var cat category.Category
		var err error
		if result.CategoryID != nil {
			cat, err = s.categoryRepository.GetByID(ctx, *result.CategoryID)
		} else {
			if strings.TrimSpace(result.CategoryName) == "" {
				result.CategoryName = "Belum Dikategorikan"
			}
			cat, err = s.categoryRepository.GetByNameAndType(ctx, result.CategoryName, result.Type)
		}
		if err != nil {
			return transaction.CreateParsedInput{}, fmt.Errorf("category not found: %s (%s)", strings.TrimSpace(result.CategoryName), result.Type)
		}
		if cat.Type != result.Type {
			return transaction.CreateParsedInput{}, errors.New("category type does not match transaction type")
		}
		input.CategoryID = &cat.ID
	} else if result.Type == "transfer" {
		if strings.TrimSpace(result.SourceAccountName) == "" {
			return transaction.CreateParsedInput{}, errors.New("transfer source account could not be determined")
		}
		if strings.TrimSpace(result.DestinationAccountName) == "" {
			return transaction.CreateParsedInput{}, errors.New("transfer destination account could not be determined")
		}
		input.SourceAccountID = accountID(ctx, s.accountRepository, result.SourceAccountName)
		input.DestinationAccountID = accountID(ctx, s.accountRepository, result.DestinationAccountName)
		if input.SourceAccountID == nil || input.DestinationAccountID == nil {
			return transaction.CreateParsedInput{}, fmt.Errorf("transfer account not found: %s -> %s", strings.TrimSpace(result.SourceAccountName), strings.TrimSpace(result.DestinationAccountName))
		}
		if *input.SourceAccountID == *input.DestinationAccountID {
			return transaction.CreateParsedInput{}, errors.New("source and destination account cannot be the same")
		}
	} else {
		return transaction.CreateParsedInput{}, errors.New("invalid parsed transaction type")
	}
	return input, nil
}

func accountID(ctx context.Context, repository accountResolver, name string) *int64 {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	value, err := repository.GetByName(ctx, name)
	if err != nil {
		return nil
	}
	return &value.ID
}
func stringPointer(value string) *string { return &value }
