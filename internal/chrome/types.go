package chrome

// Visit represents a Chrome browser visit.
type Visit struct {
	URL       string
	Title     string
	VisitedTS int64 // Unix timestamp
}
