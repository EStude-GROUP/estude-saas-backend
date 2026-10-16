package academic

import "strings"

// ClosureBlockers keeps source-owned details while preserving the academic 409 contract.
type ClosureBlockers struct{ Issues []ClosureIssue }

func (e *ClosureBlockers) Error() string {
	a := []string{}
	for _, i := range e.Issues {
		a = append(a, i.Message)
	}
	return strings.Join(a, "; ")
}
func (e *ClosureBlockers) Unwrap() error { return &Error{409, e.Error()} }
func ClosureResult(issues []ClosureIssue) error {
	if len(issues) == 0 {
		return nil
	}
	return &ClosureBlockers{Issues: issues}
}
func AddClosureIssue(issues *[]ClosureIssue, code, message string, sources []any) {
	if len(sources) > 0 {
		*issues = append(*issues, ClosureIssue{Code: code, Message: message, Count: len(sources), Sources: sources})
	}
}
