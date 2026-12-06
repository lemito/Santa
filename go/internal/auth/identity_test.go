package auth

import "testing"

func TestIdentityV3(t *testing.T) {
	h, e := HashIdentityV3("correct horse battery staple")
	if e != nil || !VerifyIdentityV3(h, "correct horse battery staple") || VerifyIdentityV3(h, "wrong") {
		t.Fatal("identity hash verification failed")
	}
}
func TestNormalizeEmail(t *testing.T) {
	if NormalizeEmail(" A@Example.com ") != "A@EXAMPLE.COM" {
		t.Fatal("normalization")
	}
}

func TestVerifyIdentityRejectsMalformedHashes(t *testing.T) {
	for _, encoded := range []string{"", "not-base64", "AQ==", "AAAAAAAAAAAAAAAAAAAAAA=="} {
		if VerifyIdentityV3(encoded, "password") {
			t.Fatalf("malformed hash %q was accepted", encoded)
		}
	}
}
