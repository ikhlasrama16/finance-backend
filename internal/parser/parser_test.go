package parser

import "testing"

func TestNormalizeText(t *testing.T) {
	if got := normalizeText("  Pembayaran   Berhasil \n"); got != "pembayaran berhasil" {
		t.Fatalf("got %q", got)
	}
}

func TestParseRupiah(t *testing.T) {
	tests := []struct {
		input string
		want  int64
		ok    bool
	}{
		{"Rp10.000", 10000, true}, {"Rp100.000", 100000, true}, {"Rp1.250.000", 1250000, true},
		{"IDR 3.551.468", 3551468, true}, {"IDR 500", 500, true},
		{"10.000,50", 10001, true}, {"not money", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, ok := parseRupiah(tt.input)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("got (%d, %v), want (%d, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestPromotionPrecedence(t *testing.T) {
	tests := []struct {
		name    string
		input   Input
		ignored bool
	}{
		{"promo", Input{Title: "Promo diskon voucher"}, true},
		{"voucher", Input{Text: "Dapatkan voucher khusus untukmu"}, true},
		{"Hadiah 1,7JT", Input{SourceApp: "ShopeePay", Title: "Hadiah 1,7JT di Hari Merdeka!", Text: "Hanya Berlaku Hari Ini! Kamu bisa dapat hadiah 1,7JT dengan kirim Saldo Kaget"}, true},
		{"E-Money promo", Input{SourceApp: "ShopeePay", Title: "Harga spesial Top Up E-Money Murah!", Text: "E-Money 20RB hanya Rp17.500. Top Up sekarang"}, true},
		{"Promo Paket Data", Input{SourceApp: "ShopeePay", Text: "Promo Paket Data Rp1 khusus buat kamu"}, true},
		{"Vote Koin", Input{SourceApp: "ShopeePay", Text: "Vote, Dapat Koin GRATIS!"}, true},
		{"Total Reward", Input{SourceApp: "ShopeePay", Text: "Total Rewardmu Siap Dibuka"}, true},
		{"Judi Online Warning", Input{SourceApp: "ShopeePay", Text: "Lindungi Diri dari Judi Online"}, true},
		{"Touch ID", Input{SourceApp: "SeaBank", Title: "Touch ID Berhasil Diaktifkan"}, true},
		{"Shopee Chat", Input{SourceApp: "Shopee", Text: "Kamu mendapat chat baru"}, true},
		{"Shopee Driver", Input{SourceApp: "Shopee", Text: "Pengemudi hampir tiba!"}, true},
		{"ShopeePay Ada Saldo s.d. Promo", Input{SourceApp: "ShopeePay", Title: "Ada saldo s.d. Rp100.000 untuk ikhlasramadhan😉", Text: "Bayar apapun pakai QRIS bisa dapat saldo s.d 100RB loh! Transaksi sekarang 👉"}, true},
		{"ShopeePay Pinjaman Tunai", Input{SourceApp: "ShopeePay", Title: "Pinjaman Tunai Siap Cair🥰", Text: "ikhlasramadhan, kamu bisa ajuin pinjaman tunai dengan bunga mulai 0.06% dan limit s.d. 100 juta! Cek limitmu👉"}, true},
		{"ShopeePay AMBIL Cashback", Input{SourceApp: "ShopeePay", Title: "AMBIL: Cashback s.d. Rp100.000💰", Text: "Bayar QRIS dijamin dapat s.d 100RB! Belanja sekarang👉"}, true},
		{"cashback transaction", Input{Title: "Pembayaran berhasil dapat cashback", Text: "Pembayaran sebesar Rp50.000 berhasil dapat cashback"}, false},
		{"QRIS with promo", Input{SourceApp: "SeaBank", Title: "Pembayaran QRIS Berhasil", Text: "Pembayaran QRIS untuk WARUNG MAKMUR sebesar Rp25.000 telah berhasil. Dapatkan diskon khusus untukmu!"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.input)
			if err != nil || (got != nil && got.Ignore) != tt.ignored {
				t.Fatalf("got %#v, err %v", got, err)
			}
		})
	}
}

func TestSeaBankRealtimeTransferClassifiesExternalAndOwnedRecipients(t *testing.T) {
	tests := []struct {
		name, title, text, typ, merchant, destination string
	}{
		{name: "external", title: "Realtime Transfer", text: "Kamu baru melakukan transfer senilai Rp26.000 kepada DHEVIA LEUYS THIAQUFYAN pada 15 Agu 2026 19:24 (WIB).", typ: "expense", merchant: "DHEVIA LEUYS THIAQUFYAN"},
		{name: "owned", title: "Realtime Transfer", text: "Kamu baru melakukan transfer senilai Rp26.000 kepada ShopeePay pada 15 Agu 2026 19:24 (WIB).", typ: "transfer", destination: "ShopeePay"},
		{name: "external without realtime title", title: "Transfer Berhasil", text: "Kamu baru melakukan transfer senilai Rp26.000 kepada DHEVIA LEUYS THIAQUFYAN pada 15 Agu 2026 19:24 (WIB).", typ: "expense", merchant: "DHEVIA LEUYS THIAQUFYAN"},
		{name: "virtual account transfer", title: "Pembayaran Berhasil", text: "Kamu telah melakukan transfer virtual account sebesar Rp10.000 kepada ShopeePay pada 16 Agu 2026 01:13 WIB", typ: "transfer", destination: "ShopeePay"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{SourceApp: "SeaBank", Title: tt.title, Text: tt.text})
			if err != nil || got == nil || got.Type != tt.typ || got.Amount != 26000 && got.Amount != 10000 || got.SourceAccountName != "SeaBank" || got.Merchant != tt.merchant || got.DestinationAccountName != tt.destination {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if tt.typ == "expense" && got.CategoryName != "Belum Dikategorikan" {
				t.Fatalf("missing default category: %#v", got)
			}
		})
	}
}

func TestSeaBankIncomingFundsUsesAmountBeforeReferenceNumber(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "SeaBank",
		Title:     "Transfer Masuk",
		Text:      "Kamu menerima transfer saldo senilai Rp393.500 ke rekening 8380. Ref. number 20260902BBBAIDJA010O9965884434.",
	})
	if err != nil || got == nil {
		t.Fatalf("got %#v, err %v", got, err)
	}
	if got.Type != "income" || got.Amount != 393500 || got.DestinationAccountName != "SeaBank" {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestLivinIncomingFundsWithAmountBetweenDanaAndMasuk(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Livin' by Mandiri",
		Title:     "Ini Dia Transaksi Terbaru Anda",
		Text:      "Dana Rp 20.000,00 masuk ke rek. ****2071. Login ke Livin' by Mandiri untuk cek Mutasi Transaksi.",
	})
	if err != nil || got == nil {
		t.Fatalf("got %#v, err %v", got, err)
	}
	if got.Type != "income" || got.Amount != 20000 || got.DestinationAccountName != "Mandiri" || got.CategoryName != "Pemasukan" {
		t.Fatalf("unexpected result %#v", got)
	}
}

func TestAccountMappingAndDetection(t *testing.T) {
	for source, want := range map[string]string{"seabank": "SeaBank", "shopeepay": "ShopeePay", "jago": "Bank Jago", "livin": "Mandiri", "brimo": "BRI", "shopee": "Shopee"} {
		if got := accountFromSource(source); got != want {
			t.Errorf("%s: got %s, want %s", source, got, want)
		}
	}
	for text, want := range map[string]string{"transfer ke Bank Jago": "Bank Jago", "dari ShopeePay": "ShopeePay", "dari BRI": "BRI", "ke SeaBank": "SeaBank", "top up Flip": "Flip"} {
		if got := detectOwnedAccount(text); got != want {
			t.Errorf("%s: got %s, want %s", text, got, want)
		}
	}
}

func TestMustParseRegressionCases(t *testing.T) {
	tests := []struct {
		name        string
		input       Input
		typ         string
		amount      int64
		source      string
		destination string
		merchant    string
		description string
	}{
		{
			name:     "SeaBank QRIS BAKSO ZAKI WONOGIRI",
			input:    Input{SourceApp: "SeaBank", Title: "Pembayaran QRIS Berhasil", Text: "Pembayaran QRIS untuk BAKSO ZAKI WONOGIRI sebesar 16.000 telah berhasil."},
			typ:      "expense",
			amount:   16000,
			source:   "SeaBank",
			merchant: "BAKSO ZAKI WONOGIRI",
		},
		{
			name:     "SeaBank QRIS FIRST LAUNDRY",
			input:    Input{SourceApp: "SeaBank", Title: "Pembayaran QRIS Berhasil", Text: "Pembayaran QRIS untuk FIRST LAUNDRY sebesar 20.300 telah berhasil."},
			typ:      "expense",
			amount:   20300,
			source:   "SeaBank",
			merchant: "FIRST LAUNDRY",
		},
		{
			name:     "SeaBank Bayar Instan",
			input:    Input{SourceApp: "SeaBank", Title: "Pembayaran Berhasil", Text: "SeaBank Bayar Instan: Pembayaran Shopee kamu sebesar Rp14.343 pada 14 Agu 2026 telah berhasil."},
			typ:      "expense",
			amount:   14343,
			source:   "SeaBank",
			merchant: "Shopee",
		},
		{
			name:     "SeaBank Realtime Transfer Outgoing",
			input:    Input{SourceApp: "SeaBank", Title: "Realtime Transfer", Text: "Realtime Transfer sebesar Rp50.000 kepada JOHN DOE pada 14 Agu 2026"},
			typ:      "expense",
			amount:   50000,
			source:   "SeaBank",
			merchant: "JOHN DOE",
		},
		{
			name:        "SeaBank Incoming Funds",
			input:       Input{SourceApp: "SeaBank", Title: "Dana Masuk", Text: "Anda menerima dana sebesar Rp100.000 dari JANE DOE pada 14 Agu 2026"},
			typ:         "income",
			amount:      100000,
			destination: "SeaBank",
			merchant:    "JANE DOE",
		},
		{
			name: "SeaBank Receipt Incoming Takoyaki",
			input: Input{
				SourceApp: "Transaksi",
				Title:     "Rincian Transaksi",
				Text:      "Rp 14.000\nDari Dhevia Leuys Thiaqufyan >\nSeaBank: 901886978210\nKe Muhammad Ikhlas Ramadhan\nSeaBank: 901647608380\nJumlah Transfer Rp 14.000\nNo. Transaksi 2026100843509676168114724\nWaktu Transaksi 08 Okt 2026, 17:52\nCatatan\nTakoyaki\nButuh Bantuan?",
			},
			typ:         "income",
			amount:      14000,
			destination: "SeaBank",
			merchant:    "Dhevia Leuys Thiaqufyan",
			description: "Takoyaki",
		},
		{
			name: "SeaBank Receipt Outgoing Transfer",
			input: Input{
				SourceApp: "Transaksi",
				Title:     "Rincian Transaksi",
				Text:      "Rp 23.500\nDari Muhammad Ikhlas Ramadhan\nSeaBank: 901647608380\nKe Dhevia Leuys Thiaqufyan >\nSeaBank: 901886978210\nJumlah Transfer Rp 23.500\nNo. Transaksi 2026100843509679643981061\nWaktu Transaksi 08 Okt 2026, 20:04\nButuh Bantuan?",
			},
			typ:      "expense",
			amount:   23500,
			source:   "SeaBank",
			merchant: "Dhevia Leuys Thiaqufyan",
		},
		{
			name: "Bank Jago Uang Keluar Receipt",
			input: Input{
				SourceApp: "Transaksi",
				Title:     "Uang Keluar",
				Text:      "Kantong Utama Uang Keluar Rp 50.000 ke John Doe pada 08 Okt 2026",
			},
			typ:      "expense",
			amount:   50000,
			source:   "Bank Jago",
			merchant: "John Doe",
		},
		{
			name: "ShopeePay QRIS Screen Receipt",
			input: Input{
				SourceApp: "Transaksi",
				Title:     "Rincian Pembayaran",
				Text:      "-Rp32.700\nBerhasil\nTotal Penghematan Rp50\nAplikasi ShopeePay 10.10 Saldo Kaget 100JT Makan KFC Rp51.000 Rp10.000\nLihat Bukti Transaksi yang Asli\nRincian Pesanan\nBayar Ke QRIS IDM TCDJ IPDA TUT H\nWaktu Selesai 27 Sep 2026 19:38\nKamu Membayar Rp32.700\nLihat Lainnya\nRincian Promo\nCashback Rp50\nDari transaksi ini\nSplit Bill",
			},
			typ:         "expense",
			amount:      32700,
			source:      "ShopeePay",
			merchant:    "IDM TCDJ IPDA TUT H",
			description: "Pembayaran QRIS ShopeePay",
		},
		{
			name: "ShopeePay QRIS Misaligned Date OCR",
			input: Input{
				SourceApp: "Transaksi",
				Title:     "Rincian Pembayaran",
				Text:      "-Rp32.700\nBerhasil\nTotal Penghematan Rp50\nAplikasi ShopeePay 10.10 Saldo Kaget 100JT\nRincian Pesanan\nBayar Ke QRIS IDM TCDJ IPDA TUT H\nWaktu Selesai\nKamu Membayar 27 Sep 2026 19:38\nRp32.700\nSplit Bill",
			},
			typ:         "expense",
			amount:      32700,
			source:      "ShopeePay",
			merchant:    "IDM TCDJ IPDA TUT H",
			description: "Pembayaran QRIS ShopeePay",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.input)
			if err != nil || got == nil {
				t.Fatalf("got %#v, err %v", got, err)
			}
			if got.Type != tt.typ || got.Amount != tt.amount || got.SourceAccountName != tt.source || got.DestinationAccountName != tt.destination {
				t.Fatalf("unexpected result %#v", got)
			}
			if tt.merchant != "" && got.Merchant != tt.merchant {
				t.Fatalf("got merchant %q, want %q", got.Merchant, tt.merchant)
			}
			if tt.description != "" && got.Description != tt.description {
				t.Fatalf("got description %q, want %q", got.Description, tt.description)
			}
		})
	}
}

func TestSeaBankBayarInstanReceipt(t *testing.T) {
	tests := []struct {
		name        string
		product     string
		typ         string
		destination string
	}{
		{name: "QRIS payment", product: "Product\nPembayaran QRIS", typ: "expense"},
		{name: "ShopeeFood payment", product: "Produk: Pembayaran ShopeeFood", typ: "expense"},
		{name: "ShopeePay top up", product: "Product\nTop Up ShopeePay", typ: "transfer", destination: "ShopeePay"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{
				SourceApp: "Transaksi",
				Title:     "Rincian Transaksi",
				Text: "Rp 6.500\nDari\nIkhlas\nSeaBank: 1000000000\nKe\nShopeePay\nUsername: contoh\n" +
					"Jumlah Transfer\nRp 6.500\nNo. Transaksi 1000000000000\nMetode Transaksi\nSeaBank Bayar Instan\n" +
					tt.product + "\nWaktu Transaksi\n02 Des 2026, 07:59\nButuh Bantuan?",
			})
			if err != nil || got == nil {
				t.Fatalf("got %#v, err %v", got, err)
			}
			if got.Type != tt.typ || got.Amount != 6500 || got.SourceAccountName != "SeaBank" || got.DestinationAccountName != tt.destination {
				t.Fatalf("unexpected result %#v", got)
			}
		})
	}
}

func TestMustFailSafelyIncompleteTransfer(t *testing.T) {
	input := Input{SourceApp: "SeaBank", Title: "Realtime Transfer", Text: "Realtime Transfer sebesar Rp50.000 pada 18/08/2026"}
	got, err := Parse(input)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if got == nil || got.ParseStatus != "FAILED" {
		t.Fatalf("expected ParseStatus FAILED for incomplete transfer, got %#v", got)
	}
}

func TestShopeePaySupportingTopUpIgnored(t *testing.T) {
	got, err := Parse(Input{SourceApp: "ShopeePay", Title: "Isi Saldo Berhasil", Text: "Pengisian saldo sebesar Rp10.000 telah ditambahkan ke ShopeePay-mu. Saldo saat ini sebesar Rp10.050."})
	if err != nil || got == nil || !got.Ignore || got.ParseStatus != "IGNORED_SUPPORTING_NOTIFICATION" {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
}

func TestShopeePayQRISCashbackPromotionIsIgnored(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "ShopeePay",
		Title:     "Saldo s.d. Rp100.000: KLAIM👉",
		Text:      "Transaksi QRIS pasti dapat s.d. 100RB! Ambil cashback saldonya 🏃💨",
	})
	if err != nil || got == nil || !got.Ignore || got.ParseStatus != "IGNORED_PROMO" {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
}

func TestShopeeMarketplaceTopUpCompletionIgnored(t *testing.T) {
	got, err := Parse(Input{SourceApp: "Shopee", Title: "Top-up Completed", Text: "Your Top up request of Rp10.000 is successful and your current balance is Rp10.050."})
	if err != nil || got == nil || !got.Ignore || got.ParseStatus != "IGNORED_SUPPORTING_NOTIFICATION" {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
}

func TestUnknownMerchantSafeFallback(t *testing.T) {
	got, err := Parse(Input{SourceApp: "SeaBank", Title: "Pembayaran Berhasil", Text: "Pembayaran sebesar Rp35.000 telah berhasil"})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "expense" || got.Amount != 35000 || got.Merchant != "" || got.CategoryName != "Belum Dikategorikan" || got.ParseStatus != "AUTO" {
		t.Fatalf("unexpected result for unknown merchant: %#v", got)
	}
}

func TestGenericConservativeParsing(t *testing.T) {
	// A Rupiah amount alone MUST NEVER create a transaction
	cases := []Input{
		{SourceApp: "SeaBank", Text: "Catatan sebesar Rp1.000"},
		{SourceApp: "SeaBank", Text: "Catatan Rp100.000 untuk besok"},
		{SourceApp: "Unknown", Text: "Info tagihan Rp50.000 belum lunas"},
	}
	for _, input := range cases {
		got, err := Parse(input)
		if err != nil {
			t.Fatalf("unexpected error %v", err)
		}
		if got != nil && !got.Ignore {
			t.Fatalf("expected nil or ignored result for arbitrary text with amount, got %#v", got)
		}
	}
}

func TestShopeePayBiFastTransferIn(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "ShopeePay",
		Title:     "Saldo ShopeePay diterima!",
		Text:      "HIELMI SULAEMAN mengirimkan dana sebesar Rp20.000 ke ShopeePay-mu melalui BI-Fast.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "income" || got.Amount != 20000 || got.DestinationAccountName != "ShopeePay" || got.Merchant != "HIELMI SULAEMAN" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestShopeeRefund(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Shopee",
		Title:     "Permintaan Pengembalian Barang Disetujui",
		Text:      "Pengajuan Pengembalian Dana 2609100NMXFHD81 disetujui. Pengembalian Dana sebesar Rp 151.200 akan dikembalikan ke ShopeePay Balance-mu dalam 1 hari kerja.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "income" || got.Amount != 151200 || got.DestinationAccountName != "ShopeePay" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestFailedTransactionIgnored(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "ShopeePay",
		Title:     "Pembayaran ke Spotify Premium ID gagal",
		Text:      "Pembayaran sebesar Rp59.900 gagal karena saldo tidak cukup. Isi saldo atau tambahkan SPayLater agar pembayaran berhasil.",
	})
	if err != nil || got == nil || !got.Ignore {
		t.Fatalf("expected failed transaction to be ignored, got %#v, err %v", got, err)
	}
}

func TestSPayLaterConfirmationIgnored(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Shopee",
		Title:     "SPayLater",
		Text:      "Congrats! Your SPayLater bill payment has been received and your limit will be restored soon.",
	})
	if err != nil || got == nil || !got.Ignore {
		t.Fatalf("expected SPayLater confirmation to be ignored, got %#v, err %v", got, err)
	}
}

func TestSeaBankRealtimeTransferWithoutRecipient(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "SeaBank",
		Title:     "Realtime Transfer",
		Text:      "Kamu baru melakukan transfer real-time senilai Rp70.000 pada 21 Aug 2026 11:24. Jika kamu tidak melakukan ini, segera hubungi 1500130.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "expense" || got.Amount != 70000 || got.SourceAccountName != "SeaBank" || got.CategoryName != "Belum Dikategorikan" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestJagoTransferOutToExternal(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Jago",
		Title:     "Jago",
		Text:      "Kamu telah melakukan transfer Rp178.500 ke DHEVIA LEUYS THIAQUFYAN. Butuh bantuan? Silakan Tanya Jago di 1500 746.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "expense" || got.Amount != 178500 || got.SourceAccountName != "Bank Jago" || got.Merchant != "DHEVIA LEUYS THIAQUFYAN" || got.CategoryName != "Belum Dikategorikan" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestJagoTransferOutToOwnedAccount(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Jago",
		Title:     "Jago",
		Text:      "Kamu telah melakukan transfer Rp50.000 ke SeaBank. Butuh bantuan? Silakan Tanya Jago di 1500 746.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "transfer" || got.Amount != 50000 || got.SourceAccountName != "Bank Jago" || got.DestinationAccountName != "SeaBank" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestJagoPaymentUsesTransactionAmountWhenFundingSourceHasAccountNumber(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Jago",
		Title:     "Pembayaran Berhasil",
		Text:      "Transaksi berhasil. Sumber Dana 103224057208. Pembayaran Rp45.900 ke CLEANMAXXX LAUNDRY.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "expense" || got.Amount != 45900 || got.SourceAccountName != "Bank Jago" {
		t.Fatalf("expected Rp45.900 expense from Bank Jago, got %#v", got)
	}
}

func TestJagoCardReceiptsUseJagoAccountAndMerchantAmount(t *testing.T) {
	tests := []struct {
		name, body, merchant string
		amount               int64
	}{
		{
			name:     "laundry acquired by BTN",
			body:     "CLEANMAXX LAUNDRY\nBNGNTPN\nBANTUL\n-Rp45.900\nID Transaksi 261212-TRQ2-VU2H3B\nDari Laundry\nSumber Dana 103224057208\nNama Acquirer BTN",
			merchant: "CLEANMAXX LAUNDRY",
			amount:   45900,
		},
		{
			name:     "fuel acquired by Mandiri",
			body:     "SPBU 4455203\nBantul (Kab)\n-Rp50.000\nID Transaksi 261207-CYQE-8CQG8W\nDari Bensin\nSumber Dana 102353904788\nNama Acquirer Bank Mandiri",
			merchant: "SPBU 4455203",
			amount:   50000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{SourceApp: "ios auto log", Title: "Transaksi berhasil", Text: tt.body})
			if err != nil || got == nil {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if got.Type != "expense" || got.Amount != tt.amount || got.SourceAccountName != "Bank Jago" || got.Merchant != tt.merchant {
				t.Fatalf("unexpected parsed card receipt: %#v", got)
			}
		})
	}
}

func TestJagoIncomingFundsFromExternal(t *testing.T) {
	tests := []struct {
		name, text, sender string
		amount             int64
	}{
		{
			name:   "menerima transfer",
			text:   "Kamu menerima transfer Rp100.000 dari BUDI SANTOSO. Butuh bantuan? Silakan Tanya Jago di 1500 746.",
			sender: "BUDI SANTOSO",
			amount: 100000,
		},
		{
			name:   "menerima uang",
			text:   "Kamu menerima uang Rp250.000 dari SITI AMINAH. Butuh bantuan? Silakan Tanya Jago di 1500 746.",
			sender: "SITI AMINAH",
			amount: 250000,
		},
		{
			name:   "uang masuk ke kantong utama",
			text:   "Uang masuk sebesar Rp75.000 dari AHMAD ke Kantong Utama kamu.",
			sender: "AHMAD",
			amount: 75000,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{
				SourceApp: "Jago",
				Title:     "Jago",
				Text:      tt.text,
			})
			if err != nil || got == nil {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if got.Type != "income" || got.Amount != tt.amount || got.DestinationAccountName != "Bank Jago" || got.Merchant != tt.sender || got.CategoryName != "Pemasukan" {
				t.Fatalf("unexpected values: %#v", got)
			}
		})
	}
}

func TestJagoIncomingFundsFromOwnedAccount(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "Jago",
		Title:     "Jago",
		Text:      "Kamu menerima transfer Rp50.000 dari SeaBank. Butuh bantuan? Silakan Tanya Jago di 1500 746.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "transfer" || got.Amount != 50000 || got.SourceAccountName != "SeaBank" || got.DestinationAccountName != "Bank Jago" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestGenericMelakukanTransfer(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "UnknownApp",
		Title:     "Info",
		Text:      "Kamu telah melakukan transfer Rp80.000 ke BUKALAPAK pada 26/09/2026.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "expense" || got.Amount != 80000 || got.Merchant != "BUKALAPAK" {
		t.Fatalf("unexpected values: %#v", got)
	}
}

func TestMandiriMutasiIncomingSalaryScreenshot(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "ios auto log",
		Title:     "Transaksi berhasil",
		Text: "Transaksi\ne-Statement\n01 Jan 2027\nTransfer Rupiah + IDR 3.551.468 00\n" +
			"Transfer antar Mandiri\nDARI JANA DHARMA INDONESIA\nGaji TAP JDI Des 26\n" +
			"Transfer Fee 202612311504558091\nAnda telah mencapai akhir mutasi transaksi bulan ini.",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "income" ||
		got.Amount != 3551468 ||
		got.DestinationAccountName != "Mandiri" ||
		got.SourceAccountName != "" ||
		got.Merchant != "JANA DHARMA INDONESIA" ||
		got.Description != "Gaji TAP JDI Des 26" ||
		got.CategoryName != "Pemasukan" ||
		got.ParseStatus != "AUTO" {
		t.Fatalf("unexpected parsed result: %#v", got)
	}
}

func TestMandiriMutasiOCRAmountVariants(t *testing.T) {
	tests := []struct {
		name   string
		amount string
		want   int64
	}{
		{name: "comma cents", amount: "+ IDR 3.551.468,00", want: 3551468},
		{name: "dot cents", amount: "+ IDR 3.551.468.00", want: 3551468},
		{name: "fused superscript cents", amount: "+ IDR 3.551.46800", want: 3551468},
		{name: "unicode superscript cents", amount: "+ IDR 3.551.468⁰⁰", want: 3551468},
		{name: "missing plus sign with DARI", amount: "IDR 3.551.468 00", want: 3551468},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{
				SourceApp: "ios auto log",
				Title:     "Transaksi berhasil",
				Text:      "Transfer Rupiah " + tt.amount + "\nTransfer antar Mandiri\nDARI JANA DHARMA INDONESIA\nGaji TAP JDI Des 26",
			})
			if err != nil || got == nil {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if got.Type != "income" || got.Amount != tt.want || got.DestinationAccountName != "Mandiri" || got.Merchant != "JANA DHARMA INDONESIA" || got.Description != "Gaji TAP JDI Des 26" {
				t.Fatalf("unexpected parsed result: %#v", got)
			}
		})
	}
}

func TestMandiriMutasiOutgoingAndOwnedTransfers(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		typ         string
		amount      int64
		source      string
		destination string
		merchant    string
		category    string
	}{
		{
			name:     "outgoing external expense",
			text:     "Transfer Rupiah - IDR 50.000 00\nTransfer antar Mandiri\nKE WARUNG MAKAN SEDERHANA\nMakan siang",
			typ:      "expense",
			amount:   50000,
			source:   "Mandiri",
			merchant: "WARUNG MAKAN SEDERHANA",
			category: "Belum Dikategorikan",
		},
		{
			name:        "outgoing owned account transfer",
			text:        "Transfer Rupiah - IDR 50.000 00\nTransfer antar Mandiri\nKE SEABANK\nTop up",
			typ:         "transfer",
			amount:      50000,
			source:      "Mandiri",
			destination: "SeaBank",
		},
		{
			name:        "incoming owned account transfer",
			text:        "Transfer Rupiah + IDR 100.000 00\nTransfer antar Mandiri\nDARI SEABANK\nPindah saldo",
			typ:         "transfer",
			amount:      100000,
			source:      "SeaBank",
			destination: "Mandiri",
		},
		{
			name:        "e-statement without word Mandiri",
			text:        "Transaksi\ne-Statement\n01 Jan 2027\nTransfer Rupiah + IDR 250.000 00\nDARI PT CONTOH MAJU\nBonus proyek",
			typ:         "income",
			amount:      250000,
			destination: "Mandiri",
			merchant:    "PT CONTOH MAJU",
			category:    "Pemasukan",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{
				SourceApp: "ios auto log",
				Title:     "Transaksi berhasil",
				Text:      tt.text,
			})
			if err != nil || got == nil {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if got.Type != tt.typ ||
				got.Amount != tt.amount ||
				got.SourceAccountName != tt.source ||
				got.DestinationAccountName != tt.destination ||
				(tt.merchant != "" && got.Merchant != tt.merchant) ||
				(tt.category != "" && got.CategoryName != tt.category) {
				t.Fatalf("unexpected parsed result: %#v", got)
			}
		})
	}
}

func TestGenericSignedIDRWithTransaksiBerhasilTitle(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "UnknownApp",
		Title:     "Transaksi berhasil",
		Text:      "Dana + IDR 250.000 dari PT CONTOH",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "income" || got.Amount != 250000 || got.CategoryName != "Pemasukan" {
		t.Fatalf("unexpected parsed result: %#v", got)
	}
}

func TestJagoTransferReceiptFromOwnedSeaBank(t *testing.T) {
	got, err := Parse(Input{
		SourceApp: "ios auto log",
		Title:     "Transaksi berhasil",
		Text: "14.48\nRincian Transaksi\nMUHAMMAD IKHLAS\nRAMADHAN\nSeabank 901647608380\nMR\n" +
			"+Rp2.200.000\nID Transaksi\n089002920820\nKe\nKantong Utama\n" +
			"Tanggal dan Waktu\n1 Januari 2027, 14.47\nCatatan\nKategori\nTabungan\nTersimpan di Kontak",
	})
	if err != nil || got == nil {
		t.Fatalf("unexpected result %#v, err %v", got, err)
	}
	if got.Type != "transfer" ||
		got.Amount != 2200000 ||
		got.SourceAccountName != "SeaBank" ||
		got.DestinationAccountName != "Bank Jago" ||
		got.CategoryName != "" ||
		got.Description == "Kategori" {
		t.Fatalf("unexpected parsed result: %#v", got)
	}
}

func TestJagoTransferReceiptVariants(t *testing.T) {
	tests := []struct {
		name        string
		text        string
		typ         string
		amount      int64
		source      string
		destination string
		merchant    string
		category    string
		description string
	}{
		{
			name:        "incoming from external sender using SeaBank",
			text:        "Rincian Transaksi\nDHEVIA LEUYS THIAQUFYAN\nSeabank 901886978210\n+Rp100.000\nID Transaksi\n089002920821\nKe\nKantong Utama\nTanggal dan Waktu\n1 Januari 2027, 15.00\nCatatan\nBayar makan\nKategori\nPemasukan",
			typ:         "income",
			amount:      100000,
			destination: "Bank Jago",
			merchant:    "DHEVIA LEUYS THIAQUFYAN",
			category:    "Pemasukan",
			description: "Bayar makan",
		},
		{
			name:        "outgoing to own SeaBank",
			text:        "Rincian Transaksi\nMUHAMMAD IKHLAS RAMADHAN\nSeabank 901647608380\n-Rp500.000\nID Transaksi\n089002920822\nDari\nKantong Utama\nTanggal dan Waktu\n1 Januari 2027, 15.05\nCatatan\nKategori\nTabungan",
			typ:         "transfer",
			amount:      500000,
			source:      "Bank Jago",
			destination: "SeaBank",
		},
		{
			name:        "outgoing to external person using SeaBank",
			text:        "Rincian Transaksi\nDHEVIA LEUYS THIAQUFYAN\nSeabank 901886978210\n-Rp75.000\nID Transaksi\n089002920823\nDari\nKantong Utama\nTanggal dan Waktu\n1 Januari 2027, 15.10\nCatatan\nPatungan\nKategori\nKeluarga",
			typ:         "expense",
			amount:      75000,
			source:      "Bank Jago",
			merchant:    "DHEVIA LEUYS THIAQUFYAN",
			category:    "Belum Dikategorikan",
			description: "Patungan",
		},
		{
			name:        "incoming to custom Jago pocket from own Mandiri",
			text:        "Rincian Transaksi\nMUHAMMAD IKHLAS RAMADHAN\nMandiri 1370012345678\n+Rp1.000.000\nID Transaksi\n089002920824\nKe\nTabungan\nTanggal dan Waktu\n1 Januari 2027, 15.15\nCatatan\nKategori\nTabungan\nTersimpan di Kontak",
			typ:         "transfer",
			amount:      1000000,
			source:      "Mandiri",
			destination: "Bank Jago",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(Input{
				SourceApp: "ios auto log",
				Title:     "Transaksi berhasil",
				Text:      tt.text,
			})
			if err != nil || got == nil {
				t.Fatalf("unexpected result %#v, err %v", got, err)
			}
			if got.Type != tt.typ ||
				got.Amount != tt.amount ||
				got.SourceAccountName != tt.source ||
				got.DestinationAccountName != tt.destination ||
				(tt.merchant != "" && got.Merchant != tt.merchant) ||
				got.CategoryName != tt.category ||
				(tt.description != "" && got.Description != tt.description) ||
				got.Description == "Kategori" {
				t.Fatalf("unexpected parsed result: %#v", got)
			}
		})
	}
}
