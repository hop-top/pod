package sync

// mergeExcludes combines user-supplied excludes with the
// defaults, deduplicating entries.
func mergeExcludes(user []string) []string {
	seen := make(map[string]struct{}, len(DefaultExcludes)+len(user))
	out := make([]string, 0, len(DefaultExcludes)+len(user))

	for _, e := range DefaultExcludes {
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	for _, e := range user {
		if _, ok := seen[e]; ok {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	return out
}

// excludeArgs converts patterns into rsync --exclude flags.
func excludeArgs(patterns []string) []string {
	args := make([]string, 0, len(patterns)*2)
	for _, p := range patterns {
		args = append(args, "--exclude", p)
	}
	return args
}
