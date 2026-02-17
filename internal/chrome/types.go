package chrome

// HistoryEntry represents a Chrome history URL summary.
type HistoryEntry struct {
	URL          string
	Title        string
	VisitCount   int
	LastVisitTS  int64
	FirstVisitTS int64
	TypedTerms   string
}
