package messages

import "testing"

func TestFormDecodingMessages(t *testing.T) {
	for _, tc := range []struct{ key, want string }{
		{"error.bad_request.title", "Request could not be read"},
		{"error.bad_request.body", "Not sent. The submitted form could not be read. Nothing changed. Go back, reload the form and try again."},
		{"error.too_large.title", "Request is too large"},
		{"error.too_large.body", "Not sent. The submitted form is too large. Nothing changed. Go back, shorten the entered text and try again."},
	} {
		t.Run(tc.key, func(t *testing.T) {
			if got := Text(tc.key); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
