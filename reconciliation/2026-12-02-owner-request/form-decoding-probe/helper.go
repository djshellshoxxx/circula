package probe

import ("errors"; "net/http")

const maxFormBodyBytes = 1 << 20

func parsePostForm(r *http.Request) error {
	// Capture this first error: ParseMultipartForm can replace it with
	// ErrNotMultipart after caching a partially decoded URL-encoded form.
	if err := r.ParseForm(); err != nil {
		return err
	}
	err := r.ParseMultipartForm(maxFormBodyBytes)
	if errors.Is(err, http.ErrNotMultipart) {
		return nil
	}
	return err
}

