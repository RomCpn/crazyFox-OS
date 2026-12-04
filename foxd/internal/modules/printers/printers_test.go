package printers

import "testing"

func TestPrinterName(t *testing.T) {
	cases := map[string]string{
		"HP LaserJet MFP M140we": "HP_LaserJet_MFP_M140we",
		"Épson ET-2850 (bureau)": "pson_ET-2850_bureau",
		"":                       "Imprimante",
		"  ":                     "Imprimante",
	}
	for in, want := range cases {
		if got := PrinterName(in); got != want {
			t.Errorf("PrinterName(%q) = %q ; attendu %q", in, got, want)
		}
	}
}

func TestOption(t *testing.T) {
	s := "copies=1 device-uri=ipp://localhost:8631/ipp/print printer-info='Imprimante du salon' printer-make-and-model='Test IPP'"
	if option(s, "printer-info") != "Imprimante du salon" || option(s, "device-uri") != "ipp://localhost:8631/ipp/print" {
		t.Fatalf("option : %q / %q", option(s, "printer-info"), option(s, "device-uri"))
	}
}
