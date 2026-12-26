package proposal

import (
	"encoding/json"
	"strings"
)

// Failure is the entire input to the local revision rule. It never receives
// Pod logs, resource metadata, report text or cluster access.
type Failure string

const ReadOnlyTmp Failure = "READ_ONLY_TMP"

// Revise returns a suggestion that must pass Generate and the sandbox checks.
func Revise(failure Failure) (string, bool) {
	if failure != ReadOnlyTmp {
		return "", false
	}
	return `{"readOnlyRootFilesystem":true,"writableTmp":true}`, true
}

// ValidateRevision checks the entire response before the line-oriented
// sandbox pipe. Only a change that adds the missing scratch volume can
// address this failure. Re-encode the two fields to send exactly one line.
func ValidateRevision(failure Failure, response string) (string, bool) {
	r, err := parse(strings.NewReader(response))
	if err != nil || failure != ReadOnlyTmp || !*r.WritableTmp {
		return "", false
	}
	line, err := json.Marshal(r)
	return string(line), err == nil
}
