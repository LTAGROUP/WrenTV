package library

// Scanning says whether a library's folders are being scanned right now, so a
// page opened in the middle of a scan shows it rather than looking idle.
func (s *Scanner) Scanning(libraryID string) bool {
	if s == nil {
		return false
	}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.scanning[libraryID]
}
