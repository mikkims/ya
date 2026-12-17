package dto

import "testing"

func TestShortenRequestReset(t *testing.T) {
	request := ShortenRequest{URL: "https://example.test/"}
	request.Reset()
	if request.URL != "" {
		t.Fatalf("URL = %q", request.URL)
	}
	var empty *ShortenRequest
	empty.Reset()
}
