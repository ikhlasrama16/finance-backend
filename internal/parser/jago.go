package parser

import (
	"regexp"
	"strings"
)

type jagoParser struct{}

// "dana" is intentionally excluded as an amount marker: notifications and
// OCR receipts often contain "Sumber Dana <account number>" before the real
// transaction amount. Matching that label used to turn the account number
// into a very large transaction amount.
var jagoAmountRE = regexp.MustCompile(`(?i)(?:transfer|uang|sebesar|senilai|pembayaran)\s*(?:rp\s*)?([\d.,]+)`)
var jagoCardAmountRE = regexp.MustCompile(`(?i)-\s*rp\s*([\d.,]+)`)
var jagoSignedAmountRE = regexp.MustCompile(`(?i)([+\-\x{2212}\x{2013}])[ \t]*rp\.?[ \t]*([\d.,]+)`)
var jagoTimeLineRE = regexp.MustCompile(`^\d{1,2}[:.]\d{2}$`)
var jagoBatteryLineRE = regexp.MustCompile(`^\d{1,3}%?$`)
var jagoInitialsRE = regexp.MustCompile(`^[A-Z]{2}$`)
var jagoAccountDigitsRE = regexp.MustCompile(`\d{6,}`)
var jagoPureSymbolRE = regexp.MustCompile(`^[^a-zA-Z0-9]+$`)
var jagoBankLineRE = regexp.MustCompile(`(?i)^(?:bank\s|(?:bca|bni|bri|bsi|cimb|permata|danamon|btn|ovo|dana|gopay|linkaja)(?:[^a-z]|$))`)
var jagoPaymentToRE = regexp.MustCompile(`(?i)\b(?:kepada|ke|dikirim ke)\b\s+(.+?)(?:\s+pada|\s+sebesar|\.|\bbutuh\b|$)`)
var jagoIncomingFromRE = regexp.MustCompile(`(?i)\bdari\b\s+(.+?)(?:\s+pada|\s+sebesar|\.|\bke\b|\bbutuh\b|$)`)

func (jagoParser) CanParse(input Input) bool {
	source := accountFromSource(input.SourceApp)
	if source == "Bank Jago" {
		return true
	}
	if isOwnedAccount(source) {
		return false
	}
	if isMandiriMutasi(input) {
		return false
	}
	if isJagoReceipt(input) {
		return true
	}
	text := strings.ToLower(combinedText(input))
	return strings.Contains(text, "bank jago") || strings.Contains(text, "kantong utama") || strings.Contains(text, "kantong jago") || strings.Contains(text, "jago")
}

func isJagoReceipt(input Input) bool {
	if isJagoCardReceipt(input) {
		return true
	}
	if source := accountFromSource(input.SourceApp); isOwnedAccount(source) && source != "Bank Jago" {
		return false
	}
	if !jagoSignedAmountRE.MatchString(combinedText(input)) {
		return false
	}
	normalized := normalizedInput(input)
	if containsAny(normalized, "kantong utama", "kantong jago", "bank jago", "tersimpan di kontak", "simpan ke kontak") {
		return true
	}
	return containsAny(normalized, "id transaksi") &&
		containsAny(normalized, "tanggal dan waktu", "kategori", "sumber dana")
}

func isJagoCardReceipt(input Input) bool {
	text := combinedText(input)
	if !jagoCardAmountRE.MatchString(text) {
		return false
	}
	normalized := normalizedInput(input)
	return containsAny(normalized, "sumber dana") &&
		containsAny(normalized, "id transaksi") &&
		containsAny(normalized, "nama acquirer")
}

func jagoExtractAmount(text string) int64 {
	if m := jagoAmountRE.FindStringSubmatch(text); len(m) >= 2 {
		if n, ok := parseRupiah(m[1]); ok && n > 0 {
			return n
		}
	}
	amount, _ := extractBestAmount(text)
	return amount
}

func (jagoParser) Parse(input Input) (*Result, error) {
	text, normalized := combinedText(input), normalizedInput(input)

	// Jago card transaction details use a signed amount and include the
	// acquiring bank and funding account number as separate receipt fields.
	// Neither field identifies the user's source account; the Jago app does.
	if amountMatch := jagoCardAmountRE.FindStringSubmatch(text); len(amountMatch) > 1 &&
		containsAny(normalized, "sumber dana", "nama acquirer") {
		if amount, ok := parseRupiah(amountMatch[1]); ok && amount > 0 {
			merchant := jagoCardReceiptMerchant(input, text)
			return &Result{
				Type:              "expense",
				Amount:            amount,
				SourceAccountName: "Bank Jago",
				Merchant:          merchant,
				CategoryName:      "Belum Dikategorikan",
				Description:       "Pembayaran Kartu Bank Jago",
				ParseStatus:       "AUTO",
				Confidence:        0.98,
			}, nil
		}
	}

	// Bank Jago "Rincian Transaksi" transfer receipts (+Rp / -Rp)
	if isJagoReceipt(input) {
		body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
		signedMatch := jagoSignedAmountRE.FindStringSubmatch(body)
		if len(signedMatch) < 3 {
			signedMatch = jagoSignedAmountRE.FindStringSubmatch(text)
		}
		if len(signedMatch) >= 3 {
			if amount, ok := parseRupiah(signedMatch[2]); ok && amount > 0 {
				sign := signedMatch[1]
				counterpartyName, headerText := jagoTransferReceiptHeader(input, text)
				note := jagoReceiptNote(input, text)
				owned := detectOwnedAccount(headerText)
				isSelfOwnedTransfer := owned != "" && owned != "Bank Jago" &&
					(isOwnerName(headerText) || counterpartyName == "" || strings.EqualFold(strings.TrimSpace(counterpartyName), owned))

				if sign == "+" {
					if isSelfOwnedTransfer {
						desc := note
						if desc == "" {
							desc = "Transfer dari " + owned + " ke Bank Jago"
						}
						return &Result{
							Type:                   "transfer",
							Amount:                 amount,
							SourceAccountName:      owned,
							DestinationAccountName: "Bank Jago",
							Description:            desc,
							ParseStatus:            "AUTO",
							Confidence:             0.98,
						}, nil
					}
					desc := note
					if desc == "" {
						desc = "Transfer Masuk Bank Jago"
					}
					return &Result{
						Type:                   "income",
						Amount:                 amount,
						DestinationAccountName: "Bank Jago",
						Merchant:               counterpartyName,
						CategoryName:           "Pemasukan",
						Description:            desc,
						ParseStatus:            "AUTO",
						Confidence:             0.95,
					}, nil
				}

				if isSelfOwnedTransfer {
					desc := note
					if desc == "" {
						desc = "Transfer dari Bank Jago ke " + owned
					}
					return &Result{
						Type:                   "transfer",
						Amount:                 amount,
						SourceAccountName:      "Bank Jago",
						DestinationAccountName: owned,
						Description:            desc,
						ParseStatus:            "AUTO",
						Confidence:             0.98,
					}, nil
				}
				desc := note
				if desc == "" {
					desc = "Transfer Keluar Bank Jago"
				}
				return &Result{
					Type:              "expense",
					Amount:            amount,
					SourceAccountName: "Bank Jago",
					Merchant:          counterpartyName,
					CategoryName:      "Belum Dikategorikan",
					Description:       desc,
					ParseStatus:       "AUTO",
					Confidence:        0.95,
				}, nil
			}
		}
	}

	// Incoming funds / transfer masuk
	if containsAny(normalized, "uang masuk", "dana masuk", "transfer masuk", "menerima dana", "menerima uang", "menerima transfer", "saldo bertambah") {
		amount := jagoExtractAmount(text)
		if amount == 0 {
			return nil, nil
		}
		sender := capture(jagoIncomingFromRE, text)
		if owned := detectOwnedAccount(sender); owned != "" && owned != "Bank Jago" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      owned,
				DestinationAccountName: "Bank Jago",
				ParseStatus:            "AUTO",
				Confidence:             0.98,
			}, nil
		}
		return &Result{
			Type:                   "income",
			Amount:                 amount,
			DestinationAccountName: "Bank Jago",
			Merchant:               sender,
			CategoryName:           "Pemasukan",
			ParseStatus:            "AUTO",
			Confidence:             0.90,
		}, nil
	}

	// Outgoing transfer / transfer keluar
	if containsAny(normalized, "uang keluar", "melakukan transfer", "transfer berhasil", "transfer keluar", "transfer senilai", "transfer sebesar", "kirim uang") {
		amount := jagoExtractAmount(text)
		if amount == 0 {
			return nil, nil
		}
		recipient := capture(jagoPaymentToRE, text)
		if recipient == "" {
			return &Result{
				Type:              "expense",
				Amount:            amount,
				SourceAccountName: "Bank Jago",
				CategoryName:      "Belum Dikategorikan",
				Description:       "Transfer Bank Jago",
				ParseStatus:       "AUTO",
				Confidence:        0.85,
			}, nil
		}
		if owned := detectOwnedAccount(recipient); owned != "" && owned != "Bank Jago" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      "Bank Jago",
				DestinationAccountName: owned,
				ParseStatus:            "AUTO",
				Confidence:             0.98,
			}, nil
		}
		return &Result{
			Type:              "expense",
			Amount:            amount,
			SourceAccountName: "Bank Jago",
			Merchant:          recipient,
			CategoryName:      "Belum Dikategorikan",
			ParseStatus:       "AUTO",
			Confidence:        0.90,
		}, nil
	}

	// Payments / pembelian / transaksi lain
	if containsAny(normalized, "pembayaran berhasil", "pembayaran sukses", "transaksi berhasil", "pembayaran sebesar", "pembelian berhasil") {
		amount := jagoExtractAmount(text)
		if amount == 0 {
			return nil, nil
		}
		recipient := capture(jagoPaymentToRE, text)
		if owned := detectOwnedAccount(recipient); owned != "" && owned != "Bank Jago" {
			return &Result{
				Type:                   "transfer",
				Amount:                 amount,
				SourceAccountName:      "Bank Jago",
				DestinationAccountName: owned,
				ParseStatus:            "AUTO",
				Confidence:             0.98,
			}, nil
		}
		return &Result{
			Type:              "expense",
			Amount:            amount,
			SourceAccountName: "Bank Jago",
			Merchant:          recipient,
			CategoryName:      "Belum Dikategorikan",
			Description:       "Pembayaran Bank Jago",
			ParseStatus:       "AUTO",
			Confidence:        0.90,
		}, nil
	}

	return nil, nil
}

func jagoCardReceiptMerchant(input Input, combined string) string {
	body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
	if body == "" {
		body = combined
	}
	if amountIndex := jagoCardAmountRE.FindStringIndex(body); amountIndex != nil {
		body = body[:amountIndex[0]]
	}
	for _, line := range strings.Split(body, "\n") {
		merchant := cleanCapture(line)
		if merchant == "" || containsAny(merchant, "rincian transaksi", "transaksi", "sukses", "berhasil", "pembayaran") {
			continue
		}
		return merchant
	}
	return ""
}

func jagoIsHeaderBoilerplate(line string) bool {
	lower := normalizeText(line)
	if lower == "" {
		return true
	}
	if jagoTimeLineRE.MatchString(line) || jagoBatteryLineRE.MatchString(line) || jagoPureSymbolRE.MatchString(line) {
		return true
	}
	switch lower {
	case "rincian transaksi", "transaksi", "transaksi berhasil", "berhasil", "sukses", "pembayaran", "kembali":
		return true
	}
	return false
}

func jagoIsBankOrAccountLine(line string) bool {
	return detectOwnedAccount(line) != "" ||
		jagoAccountDigitsRE.MatchString(line) ||
		jagoBankLineRE.MatchString(strings.TrimSpace(line))
}

func jagoTransferReceiptHeader(input Input, combined string) (string, string) {
	body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
	if body == "" {
		body = combined
	}
	if idx := jagoSignedAmountRE.FindStringIndex(body); idx != nil {
		body = body[:idx[0]]
	}

	var headerLines []string
	var nameLines []string
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || jagoIsHeaderBoilerplate(line) {
			continue
		}
		if len(headerLines) > 0 && jagoInitialsRE.MatchString(line) {
			continue
		}
		headerLines = append(headerLines, line)
		if !jagoIsBankOrAccountLine(line) {
			nameLines = append(nameLines, line)
		}
	}

	headerText := strings.Join(headerLines, " ")
	counterpartyName := cleanCapture(strings.Join(nameLines, " "))
	if counterpartyName == "" {
		if owned := detectOwnedAccount(headerText); owned != "" {
			counterpartyName = owned
		}
	}
	return counterpartyName, headerText
}

func jagoIsNoteBoilerplate(line string) bool {
	lower := normalizeText(line)
	if lower == "" {
		return true
	}
	return containsAny(lower,
		"kategori",
		"tersimpan di kontak",
		"simpan ke kontak",
		"butuh bantuan",
		"bagikan",
		"unduh",
		"tanggal dan waktu",
		"id transaksi",
		"sumber dana",
		"nama acquirer",
	) || lower == "dari" || lower == "ke"
}

func jagoReceiptNote(input Input, combined string) string {
	body := strings.TrimSpace(strings.Join([]string{input.Text, input.BigText}, "\n"))
	if body == "" {
		body = combined
	}
	if idx := jagoSignedAmountRE.FindStringIndex(body); idx != nil {
		body = body[idx[1]:]
	}

	lines := strings.Split(body, "\n")
	for i, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		lower := strings.ToLower(line)
		if !strings.HasPrefix(lower, "catatan") {
			continue
		}
		rest := strings.TrimSpace(line[len("catatan"):])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
		if rest != "" {
			if jagoIsNoteBoilerplate(rest) {
				return ""
			}
			return cleanCapture(rest)
		}
		for j := i + 1; j < len(lines); j++ {
			nextLine := strings.TrimSpace(lines[j])
			if nextLine == "" {
				continue
			}
			if jagoIsNoteBoilerplate(nextLine) {
				return ""
			}
			return cleanCapture(nextLine)
		}
		return ""
	}
	return ""
}
