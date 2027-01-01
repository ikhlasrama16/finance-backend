package parser

import (
	"regexp"
	"strings"
)

type mandiriParser struct{}

var (
	mandiriSignedAmountRE   = regexp.MustCompile(`(?i)([+\-\x{2212}\x{2013}])[ \t]*(?:idr|rp\.?)[ \t]*(\d{1,3}(?:\.\d{3})+(?:[,.]\d{1,2}|\d{2})?|\d+(?:[,.]\d{1,2})?)`)
	mandiriSignedIDRRE      = regexp.MustCompile(`(?i)[+\-\x{2212}\x{2013}][ \t]*idr[ \t]*\d`)
	mandiriCurrencyAmountRE = regexp.MustCompile(`(?i)\b(?:idr|rp\.?)[ \t]*(\d{1,3}(?:\.\d{3})+(?:[,.]\d{1,2}|\d{2})?|\d+(?:[,.]\d{1,2})?)`)
	mandiriDotCentsRE       = regexp.MustCompile(`^(\d+(?:\.\d{3})*)\.(\d{2})$`)
	mandiriFusedCentsRE     = regexp.MustCompile(`^(\d{1,3}(?:\.\d{3})+)(\d{2})$`)

	mandiriDariLineRE = regexp.MustCompile(`(?i)^dari\s+(.+)$`)
	mandiriKeLineRE   = regexp.MustCompile(`(?i)^(?:ke|kepada|untuk)\s+(.+)$`)
	mandiriDariTextRE = regexp.MustCompile(`(?i)\bdari\b\s+(.+?)(?:\s+(?:transfer\s+fee|pada|sebesar|senilai|ke\s+rek|login\s+ke|anda\s+telah)|\.|\r?\n|$)`)
	mandiriKeTextRE   = regexp.MustCompile(`(?i)\b(?:kepada|ke|untuk)\b\s+(.+?)(?:\s+(?:transfer\s+fee|pada|sebesar|senilai|dari\s+rek|login\s+ke|anda\s+telah)|\.|\r?\n|$)`)

	mandiriOutgoingFundsRE = regexp.MustCompile(`(?is)\bdana\b.{0,80}\bkeluar\b`)
)

func isMandiriMutasi(input Input) bool {
	if source := accountFromSource(input.SourceApp); isOwnedAccount(source) && source != "Mandiri" {
		return false
	}
	text := combinedText(input)
	lowerText := strings.ToLower(text)
	if isJagoCardReceipt(input) || strings.Contains(lowerText, "nama acquirer") {
		return false
	}
	if mandiriSignedIDRRE.MatchString(text) || strings.Contains(lowerText, "livin") {
		return true
	}
	return (strings.Contains(lowerText, "e-statement") || strings.Contains(lowerText, "mandiri")) &&
		containsAny(lowerText, "transfer rupiah", "transfer antar mandiri", "mutasi transaksi", "akhir mutasi")
}

func (mandiriParser) CanParse(input Input) bool {
	source := accountFromSource(input.SourceApp)
	if source == "Mandiri" {
		return true
	}
	if isOwnedAccount(source) {
		return false
	}
	lowerText := strings.ToLower(combinedText(input))
	if isJagoCardReceipt(input) || strings.Contains(lowerText, "nama acquirer") {
		return false
	}
	return isMandiriMutasi(input) || strings.Contains(lowerText, "mandiri")
}

func parseMandiriAmount(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return 0, false
	}
	if m := mandiriDotCentsRE.FindStringSubmatch(s); len(m) == 3 {
		return parseRupiah(m[1] + "," + m[2])
	}
	if m := mandiriFusedCentsRE.FindStringSubmatch(s); len(m) == 3 {
		return parseRupiah(m[1] + "," + m[2])
	}
	return parseRupiah(s)
}

func mandiriIsBoilerplateLine(line string) bool {
	lower := normalizeText(line)
	if lower == "" {
		return true
	}
	if containsAny(lower,
		"transfer fee",
		"anda telah mencapai",
		"akhir mutasi",
		"mutasi transaksi",
		"transaksi bulan ini",
		"login ke livin",
		"e-statement",
		"transfer antar",
		"transfer rupiah",
		"butuh bantuan",
		"id transaksi",
	) {
		return true
	}
	if strings.HasPrefix(lower, "transfer ke ") ||
		strings.HasPrefix(lower, "transfer dari ") ||
		strings.HasPrefix(lower, "no.") ||
		strings.HasPrefix(lower, "ref.") ||
		strings.HasPrefix(lower, "ref ") ||
		lower == "ref" {
		return true
	}
	if mandiriSignedAmountRE.MatchString(line) || mandiriCurrencyAmountRE.MatchString(line) {
		return true
	}
	return false
}

func mandiriIsIgnoredParty(party, direction string) bool {
	lower := strings.ToLower(strings.TrimSpace(party))
	if strings.HasPrefix(lower, "rek") || strings.HasPrefix(lower, "rekening") {
		return true
	}
	if direction == "ke" && strings.HasPrefix(lower, "livin") {
		return true
	}
	return false
}

func mandiriExtractPartyAndNote(input Input, direction string) (string, string) {
	body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
	lines := strings.Split(body, "\n")

	var lineRE, textRE *regexp.Regexp
	if direction == "dari" {
		lineRE = mandiriDariLineRE
		textRE = mandiriDariTextRE
	} else {
		lineRE = mandiriKeLineRE
		textRE = mandiriKeTextRE
	}

	party := ""
	note := ""

	for i, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		candidate := ""
		nextIdx := i + 1
		if m := lineRE.FindStringSubmatch(line); len(m) >= 2 {
			candidate = cleanCapture(m[1])
		} else if (direction == "dari" && strings.EqualFold(line, "dari")) ||
			(direction == "ke" && (strings.EqualFold(line, "ke") || strings.EqualFold(line, "kepada") || strings.EqualFold(line, "untuk"))) {
			if i+1 < len(lines) {
				candidate = cleanCapture(lines[i+1])
				nextIdx = i + 2
			}
		}
		if candidate == "" {
			continue
		}
		if mandiriIsIgnoredParty(candidate, direction) || !isValidMerchantName(candidate) {
			continue
		}
		party = candidate
		for j := nextIdx; j < len(lines); j++ {
			nextLine := strings.TrimSpace(lines[j])
			if nextLine == "" {
				continue
			}
			if !mandiriIsBoilerplateLine(nextLine) {
				note = nextLine
			}
			break
		}
		break
	}

	if party == "" {
		text := body
		if text == "" {
			text = combinedText(input)
		}
		if m := textRE.FindStringSubmatch(text); len(m) >= 2 {
			candidate := cleanCapture(m[1])
			if !mandiriIsIgnoredParty(candidate, direction) && isValidMerchantName(candidate) {
				party = candidate
			}
		}
	}

	return party, note
}

func (mandiriParser) Parse(input Input) (*Result, error) {
	body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
	text := combinedText(input)
	normalized := normalizedInput(input)

	// 1. Explicit signed amount (+ IDR / - IDR / + Rp / - Rp)
	signedMatch := mandiriSignedAmountRE.FindStringSubmatch(body)
	if len(signedMatch) < 3 {
		signedMatch = mandiriSignedAmountRE.FindStringSubmatch(text)
	}
	if len(signedMatch) >= 3 {
		amount, ok := parseMandiriAmount(signedMatch[2])
		if ok && amount > 0 {
			sign := signedMatch[1]
			if sign == "+" {
				sender, note := mandiriExtractPartyAndNote(input, "dari")
				desc := note
				if desc == "" {
					desc = "Transfer Masuk Mandiri"
				}
				if owned := detectOwnedAccount(sender); owned != "" && owned != "Mandiri" {
					return &Result{
						Type:                   "transfer",
						Amount:                 amount,
						SourceAccountName:      owned,
						DestinationAccountName: "Mandiri",
						Description:            desc,
						ParseStatus:            "AUTO",
						Confidence:             0.96,
					}, nil
				}
				return &Result{
					Type:                   "income",
					Amount:                 amount,
					DestinationAccountName: "Mandiri",
					Merchant:               sender,
					CategoryName:           "Pemasukan",
					Description:            desc,
					ParseStatus:            "AUTO",
					Confidence:             0.95,
				}, nil
			}

			recipient, note := mandiriExtractPartyAndNote(input, "ke")
			desc := note
			if desc == "" {
				desc = "Transaksi Mandiri"
			}
			if owned := detectOwnedAccount(recipient); owned != "" && owned != "Mandiri" {
				return &Result{
					Type:                   "transfer",
					Amount:                 amount,
					SourceAccountName:      "Mandiri",
					DestinationAccountName: owned,
					Description:            desc,
					ParseStatus:            "AUTO",
					Confidence:             0.96,
				}, nil
			}
			return &Result{
				Type:              "expense",
				Amount:            amount,
				SourceAccountName: "Mandiri",
				Merchant:          recipient,
				CategoryName:      "Belum Dikategorikan",
				Description:       desc,
				ParseStatus:       "AUTO",
				Confidence:        0.95,
			}, nil
		}
	}

	// 2. Unsigned Mandiri notifications / receipts
	var amount int64
	if m := mandiriCurrencyAmountRE.FindStringSubmatch(text); len(m) >= 2 {
		if n, ok := parseMandiriAmount(m[1]); ok && n > 0 {
			amount = n
		}
	}
	if amount == 0 {
		amount, _ = extractBestAmount(text)
	}
	if amount <= 0 {
		return nil, nil
	}

	sender, senderNote := mandiriExtractPartyAndNote(input, "dari")
	recipient, recipientNote := mandiriExtractPartyAndNote(input, "ke")

	hasExplicitOutgoing := containsAny(normalized, "keluar", "debit", "pembayaran", "pembelian", "tarik tunai", "qris")
	hasDariOnly := sender != "" && !isOwnerName(sender) && !hasExplicitOutgoing && recipient == ""

	if genericIncomingFundsRE.MatchString(text) ||
		containsAny(normalized, "transfer masuk", "menerima dana", "menerima transfer", "menerima uang", "uang masuk", "saldo bertambah", "kredit") ||
		hasDariOnly {
		if owned := detectOwnedAccount(sender); owned != "" && owned != "Mandiri" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      owned,
				DestinationAccountName: "Mandiri",
				Description:            senderNote,
				ParseStatus:            "AUTO",
				Confidence:             0.92,
			}, nil
		}
		return &Result{
			Type:                   "income",
			Amount:                 amount,
			DestinationAccountName: "Mandiri",
			Merchant:               sender,
			CategoryName:           "Pemasukan",
			Description:            senderNote,
			ParseStatus:            "AUTO",
			Confidence:             0.90,
		}, nil
	}

	if mandiriOutgoingFundsRE.MatchString(text) ||
		containsAny(normalized, "dana keluar", "uang keluar", "transfer keluar", "transfer berhasil", "berhasil dikirim", "dana terkirim", "melakukan transfer") {
		if owned := detectOwnedAccount(recipient); owned != "" && owned != "Mandiri" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      "Mandiri",
				DestinationAccountName: owned,
				Description:            recipientNote,
				ParseStatus:            "AUTO",
				Confidence:             0.90,
			}, nil
		}
		return &Result{
			Type:              "expense",
			Amount:            amount,
			SourceAccountName: "Mandiri",
			Merchant:          recipient,
			CategoryName:      "Belum Dikategorikan",
			Description:       recipientNote,
			ParseStatus:       "AUTO",
			Confidence:        0.88,
		}, nil
	}

	if containsAny(normalized, "pembayaran berhasil", "pembayaran sukses", "pembelian berhasil", "pembayaran", "pembelian", "qris", "debit", "transaksi berhasil") {
		if owned := detectOwnedAccount(recipient); owned != "" && owned != "Mandiri" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      "Mandiri",
				DestinationAccountName: owned,
				Description:            recipientNote,
				ParseStatus:            "AUTO",
				Confidence:             0.88,
			}, nil
		}
		return &Result{
			Type:              "expense",
			Amount:            amount,
			SourceAccountName: "Mandiri",
			Merchant:          recipient,
			CategoryName:      "Belum Dikategorikan",
			Description:       recipientNote,
			ParseStatus:       "AUTO",
			Confidence:        0.85,
		}, nil
	}

	return nil, nil
}
