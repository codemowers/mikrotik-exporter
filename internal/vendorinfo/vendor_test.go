package vendorinfo

import "testing"

func TestLookup(t *testing.T) {
	for mac, want := range map[string]string{"52:54:00:fa:fa:fa": "QEMU/KVM virtual machine", "30:23:03:00:00:01": "Belkin International Inc.", "f8:ff:c2:fa:fa:fa": "Apple, Inc.", "invalid": ""} {
		if got := Lookup(mac); got != want {
			t.Errorf("%s: %q, want %q", mac, got, want)
		}
	}
}
func TestPrefixLengths(t *testing.T) {
	db := load("AA:BB:CC\tShort\tBroad\nAA:BB:CC:D0/28\tShort\tNarrow\nAA:BB:CC:DD:E0/36\tShort\tSpecific\n")
	if db[24][0xaabbcc] != "Broad" || db[28][0xaabbccd] != "Narrow" || db[36][0xaabbccdde] != "Specific" {
		t.Fatal(db)
	}
}
