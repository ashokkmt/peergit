package collaboration

import "testing"

func TestPublicHTTPS(t *testing.T) {
	for _, raw := range []string{"https://workshop.example.org/form?a=b#step", "https://8.8.8.8/", "https://[2001:4860::8888]/"} {
		if !publicHTTPS(raw) {
			t.Errorf("rejected external HTTPS URL %q", raw)
		}
	}
	for _, raw := range []string{"http://example.org", "//example.org", "https://user@example.org", "https://example.org\\@127.0.0.1/",
		"https://localhost.", "https://x.localhost/", "https://172.16.1.3", "https://127.0.0.1", "https://127.1", "https://0x7f000001",
		"https://2130706433/", "https://[::ffff:127.0.0.1]/", "https://[fe80::1%25en0]/", "https://[fc00::1]/", "https://100.64.0.1/",
		"https://169.254.169.254/", "https://example.org:100000/"} {
		if publicHTTPS(raw) {
			t.Errorf("accepted unsafe HTTPS URL %q", raw)
		}
	}
}
