package names

import "testing"

func TestContainsSeesThroughLookalikes(t *testing.T) {
	brands := []string{"Collumii", "Metatrash"}
	for _, name := range []string{
		"collumii-payments", "Collumii Billing", "co11umii", "c0llumii", "colummii",
		"colIumii", "c-o-l-l-u-m-i-i", "collurnii", "\u0421ollumii", "ｃｏｌｌｕｍｉｉ",
		"cöllumïi", "my-collumii-help", "METATRASH support", "meta-tr4sh",
	} {
		if Contains(name, brands) == "" {
			t.Errorf("%q passed", name)
		}
	}
	for _, name := range []string{
		"dave-zap", "acme", "columbia", "columns", "Accounts", "Payments", "badminton",
		"meta", "trash", "Collected minutes",
	} {
		if w := Contains(name, brands); w != "" {
			t.Errorf("%q refused for %q", name, w)
		}
	}
	if Contains("ab-club", []string{"ab"}) != "" {
		t.Error("a brand under three letters blocked a name")
	}
}

func TestIsReservedWhole(t *testing.T) {
	for _, name := range []string{"support", "supp0rt", "s-u-p-p-o-r-t", "billing", "b1lling", "adm1n", "Security", "verify"} {
		if Is(name, Reserved) == "" {
			t.Errorf("%q passed", name)
		}
	}
	for _, name := range []string{"acme-support", "acme-billing", "dave", "badminton", "secure-docs", ""} {
		if w := Is(name, Reserved); w != "" {
			t.Errorf("%q refused for %q", name, w)
		}
	}
}

func TestInvisible(t *testing.T) {
	for _, s := range []string{"Coll\u200bumii", "abc\u202edcba", "a\u00adb", "\ufeffx", "a\u2066b"} {
		if !Invisible(s) {
			t.Errorf("%q passed", s)
		}
	}
	for _, s := range []string{"Accounts", "Café", "日本語", "Ünïcödé space"} {
		if Invisible(s) {
			t.Errorf("%q refused", s)
		}
	}
}

func TestCardNumber(t *testing.T) {
	for _, s := range []string{
		"4111111111111111", "4111 1111 1111 1111", "4111-1111-1111-1111",
		"card: 5555 5555 5555 4444 exp 12/29", "378282246310005", "6011111111111117",
		"3530111333300000", "30569309025904", "2223003122003222",
	} {
		if !CardNumber(s) {
			t.Errorf("%q passed", s)
		}
	}
	for _, s := range []string{
		"", "4111111111111112", "Phone 0412 345 678", "2026-12-20", "123456789012345678901234",
		"490154203237518", // an IMEI: 15 digits, passes Luhn, no card starts so
		"order 41111111111111110000", "1234 5678 9012 3456",
	} {
		if CardNumber(s) {
			t.Errorf("%q refused", s)
		}
	}
}
