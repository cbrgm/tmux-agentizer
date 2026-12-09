package agent

import "regexp"

// What agents report ends up in the list, in tmux messages and in desktop
// notifications. A command an agent asks permission for can carry a secret,
// so text is masked before it is stored. This is a best effort over common
// shapes, not a guarantee.
var (
	// A name that says it is a secret, as name=value or name: value.
	secretAssignment = regexp.MustCompile(`(?i)([a-z0-9_-]*(?:token|secret|passw(?:or)?d|api[_-]?key|access[_-]?key|credential)[a-z0-9_-]*["']?\s*[=:]\s*["']?)[^\s"']+`)
	// A flag followed by its value, as in --password hunter2.
	secretFlag = regexp.MustCompile(`(?i)(--?(?:token|secret|password|passwd|api[_-]?key|access[_-]?key)\s+)\S+`)
	// An Authorization header value.
	secretHeader = regexp.MustCompile(`(?i)((?:bearer|basic)\s+)[a-z0-9._~+/=-]{8,}`)
	// A password inside a URL.
	secretURL = regexp.MustCompile(`(://[^/\s:@]+:)[^@\s]+@`)
	// Tokens that are recognizable by their shape alone.
	secretToken = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-[A-Za-z0-9_-]{16,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})`)
)

const masked = "***"

func mask(text string) string {
	text = secretToken.ReplaceAllString(text, masked)
	text = secretURL.ReplaceAllString(text, "${1}"+masked+"@")
	text = secretHeader.ReplaceAllString(text, "${1}"+masked)
	text = secretFlag.ReplaceAllString(text, "${1}"+masked)
	return secretAssignment.ReplaceAllString(text, "${1}"+masked)
}
