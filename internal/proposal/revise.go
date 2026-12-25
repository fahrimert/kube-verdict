package proposal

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
