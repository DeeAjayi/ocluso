package commitcheck

// Keys returns the provider keys in text, for counting distinct ones. The
// caller must not show them.
func (f *Finder) Keys(text []byte) []string {
	var out []string
	for _, s := range f.find(text) {
		out = append(out, string(text[s.start:s.end]))
	}
	return out
}
