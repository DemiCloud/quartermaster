package hook

import (
	"regexp"
	"strings"
)

var (
	quoted     = regexp.MustCompile(`'[^']*'|"(?:\\.|[^"\\])*"`)
	teeRe      = regexp.MustCompile(`(^|[|;&]\s*)tee\s`)
	sedInplace = regexp.MustCompile(`(^|[|;&]\s*)sed\s+(-\w*\s+)*-\w*i`)
	readCmd    = regexp.MustCompile(`^(cat|head|tail)\s`)
	grepCmd    = regexp.MustCompile(`^(grep|egrep|rg)\s`)
	findCmd    = regexp.MustCompile(`^find\s`)
	gitCmd     = regexp.MustCompile(`^(git|gh)\s`)
	builtinWhy = regexp.MustCompile(`#\s*builtin-insufficient:\s*\S.{9,}`)
)

// writesFile reports whether bare (quotes already blanked) redirects output
// to a file: a ">" or ">>" not preceded by a digit, "&" or ">", followed
// (after spaces) by a target that is not /dev/null, "&" or a separator.
func writesFile(bare string) bool {
	for i := 0; i < len(bare); i++ {
		if bare[i] != '>' {
			continue
		}
		if i > 0 && strings.IndexByte("0123456789&>", bare[i-1]) >= 0 {
			continue
		}
		j := i + 1
		if j < len(bare) && bare[j] == '>' {
			j++
		}
		for j < len(bare) && strings.IndexByte(" \t\r\n\f\v", bare[j]) >= 0 {
			j++
		}
		if j >= len(bare) || strings.IndexByte("|&;", bare[j]) >= 0 || strings.HasPrefix(bare[j:], "/dev/null") || strings.HasPrefix(strings.ToLower(bare[j:]), "nul") {
			continue
		}
		return true
	}
	return false
}

// BuiltinCheck denies shell file I/O that a built-in tool handles. A
// trailing "# builtin-insufficient: <reason>" comment (reason of 10+ chars)
// allows the command. It returns nil to allow.
func BuiltinCheck(cmd string) *Decision {
	d, _ := BuiltinDecide(cmd)
	return d
}

// BuiltinDecide is BuiltinCheck that also reports a bypass: the command would
// have been denied but for its builtin-insufficient comment.
func BuiltinDecide(cmd string) (d *Decision, bypassed bool) {
	bare := quoted.ReplaceAllString(cmd, "''")
	first := strings.TrimSpace(bare)
	var reason, rule string
	switch {
	case gitCmd.MatchString(first):
		// commit and PR messages legitimately use heredocs
	case strings.Contains(bare, "<<"):
		reason = "heredoc file creation: use the Write tool"
		rule = "builtin-heredoc"
	case writesFile(bare):
		reason = "shell redirect writing a file: use Write/Edit"
		rule = "builtin-redirect"
	case teeRe.MatchString(bare):
		reason = "tee writing a file: use Write/Edit"
		rule = "builtin-tee"
	case sedInplace.MatchString(bare):
		reason = "sed -i: use the Edit tool"
		rule = "builtin-sed-i"
	case readCmd.MatchString(first):
		reason = "reading a file: use the Read tool"
		rule = "builtin-read"
	case grepCmd.MatchString(first):
		reason = "searching content: use the Grep tool"
		rule = "builtin-grep"
	case findCmd.MatchString(first):
		reason = "finding files: use the Glob tool"
		rule = "builtin-find"
	}
	if reason == "" {
		return nil, false
	}
	if builtinWhy.MatchString(cmd) {
		return nil, true
	}
	return &Decision{Rule: rule, Reason: "Blocked [" + rule + "] (" + reason + "). Use built-in tools (Read/Write/Edit/Grep/Glob) first. " +
		"If they truly cannot do this, retry the same command with a trailing comment line: " +
		"# builtin-insufficient: <specific reason, >=10 chars>"}, false
}
