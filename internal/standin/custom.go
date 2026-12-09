package standin

// Custom builds a Provider for an arbitrary host, for a caller (the broker)
// that pins the host and the auth header itself instead of using one of the
// known providers. headers are the request headers that may carry the key;
// "Authorization" is rewritten as "Bearer <value>", any other header is set
// to the value verbatim. prefix may be "" (the stand-in still carries the
// ocluso marker). The host is the only place the key is ever sent.
func Custom(name, host string, headers []string, prefix string) *Provider {
	return &Provider{
		Name:    name,
		host:    host,
		headers: append([]string(nil), headers...),
		prefix:  prefix,
	}
}
