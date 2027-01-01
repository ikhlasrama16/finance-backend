package parser

import (
	"regexp"
	"strings"
)

type genericParser struct{}

var genericMerchantRE = regexp.MustCompile(`(?i)\b(?:kepada|ke)\b\s+(.+?)(?:\s+pada|\s+sebesar|\.|$)`)
var genericFromRE = regexp.MustCompile(`(?i)\bdari\b\s+(.+?)(?:\s+pada|\s+sebesar|\.|$)`)
var genericAtRE = regexp.MustCompile(`(?i)\bdi\b\s+(.+?)(?:\s+sebesar|\.|$)`)
var genericIncomingFundsRE = regexp.MustCompile(`(?is)\bdana\b.{0,80}\bmasuk\b`)
var genericSignedPlusRE = regexp.MustCompile(`(?i)\+[ \t]*(?:rp\.?|idr)[ \t]*\d`)
var genericSignedMinusRE = regexp.MustCompile(`(?i)[-\x{2212}\x{2013}][ \t]*(?:rp\.?|idr)[ \t]*\d`)

func isValidMerchantName(name string) bool {
	name = strings.TrimSpace(name)
	if len(name) < 2 {
		return false
	}
	letterCount := 0
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			letterCount++
		}
	}
	if letterCount < 2 {
		return false
	}
	lower := strings.ToLower(name)
	if containsAny(lower, "rincian", "transaksi", "berhasil", "sukses", "bantuan", "bagikan", "ulangi", "kantong utama", "butuh bantuan") {
		return false
	}
	return true
}

func (genericParser) CanParse(input Input) bool { return true }
func (genericParser) Parse(input Input) (*Result, error) {
	text, normalized := combinedText(input), normalizedInput(input)
	amount, ok := extractBestAmount(text)
	if !ok {
		return nil, nil
	}
	source := accountFromSource(input.SourceApp)
	if !isOwnedAccount(source) {
		source = detectOwnedAccount(text)
	}
	destination := ""
	merchant := capture(genericMerchantRE, text)
	if !isValidMerchantName(merchant) {
		merchant = capture(genericAtRE, text)
	}
	if !isValidMerchantName(merchant) {
		merchant = ""
	}
	if owned := detectOwnedAccount(merchant); owned != "" {
		destination = owned
	}
	if genericIncomingFundsRE.MatchString(text) || containsAny(normalized, "transfer masuk", "menerima dana", "menerima transfer", "menerima uang", "uang masuk", "saldo bertambah", "isi saldo berhasil", "top up berhasil") || genericSignedPlusRE.MatchString(text) {
		from := capture(genericFromRE, text)
		if !isValidMerchantName(from) {
			from = ""
		}
		if owned := detectOwnedAccount(from); owned != "" && isOwnedAccount(source) && owned != source {
			return &Result{Type: "transfer", Amount: amount, SourceAccountName: owned, DestinationAccountName: source, ParseStatus: "AUTO", Confidence: 0.85}, nil
		}
		return &Result{Type: "income", Amount: amount, DestinationAccountName: sourceIfOwned(source), Merchant: from, CategoryName: "Pemasukan", ParseStatus: "AUTO", Confidence: 0.85}, nil
	}
	if containsAny(normalized, "transfer berhasil", "berhasil dikirim", "dana terkirim", "transfer keluar", "kirim uang berhasil", "melakukan transfer") {
		if destination != "" && isOwnedAccount(source) {
			return &Result{Type: "transfer", Amount: amount, SourceAccountName: source, DestinationAccountName: destination, ParseStatus: "AUTO", Confidence: 0.82}, nil
		}
		return &Result{Type: "expense", Amount: amount, SourceAccountName: sourceIfOwned(source), Merchant: merchant, CategoryName: "Belum Dikategorikan", ParseStatus: "NEEDS_REVIEW", Confidence: 0.82}, nil
	}
	if containsAny(normalized, "uang keluar", "pembayaran berhasil", "pembayaran sukses", "pembelian berhasil", "pembayaran", "qris", "pembelian", "bayar", "payment successful", "debit") || genericSignedMinusRE.MatchString(text) {
		return &Result{Type: "expense", Amount: amount, SourceAccountName: sourceIfOwned(source), Merchant: merchant, CategoryName: "Belum Dikategorikan", ParseStatus: "AUTO", Confidence: 0.78}, nil
	}
	if containsAny(normalized, "gaji", "salary", "payroll", "bonus", "pendapatan", "cashback diterima") {
		return &Result{Type: "income", Amount: amount, DestinationAccountName: sourceIfOwned(source), Merchant: merchant, CategoryName: "Pemasukan", ParseStatus: "AUTO", Confidence: 0.80}, nil
	}
	if containsAny(normalized, "transaksi berhasil") {
		return &Result{Type: "expense", Amount: amount, SourceAccountName: sourceIfOwned(source), Merchant: merchant, CategoryName: "Belum Dikategorikan", ParseStatus: "AUTO", Confidence: 0.78}, nil
	}
	return nil, nil
}

func sourceIfOwned(name string) string {
	if isOwnedAccount(name) {
		return name
	}
	return ""
}
