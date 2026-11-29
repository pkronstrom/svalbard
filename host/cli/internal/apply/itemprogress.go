package apply

import "github.com/pkronstrom/svalbard/host/cli/internal/downloader"

// itemProgress turns an item's files, reported one at a time, into the
// item's progress: finished files count as received, and no total is given,
// so the page measures against the item's planned size instead of taking one
// finished file for the whole item.
type itemProgress struct {
	report          downloader.ProgressFunc
	before, current int64
}

func newItemProgress(report downloader.ProgressFunc) *itemProgress {
	return &itemProgress{report: report}
}

// file is the ProgressFunc for the file being fetched.
func (p *itemProgress) file(downloaded, _ int64) {
	p.current = downloaded
	if p.report != nil {
		p.report(p.before+downloaded, 0)
	}
}

// done counts the current file as received; failed drops it.
func (p *itemProgress) done()   { p.before, p.current = p.before+p.current, 0 }
func (p *itemProgress) failed() { p.current = 0 }
