package auth

import "html"

func htmlEscape(value string) string {
	return html.EscapeString(value)
}
