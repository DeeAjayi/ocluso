package cli

import (
	"regexp"
	"sort"
	"strings"

	"github.com/DeeAjayi/ocluso/internal/checks"
	"github.com/DeeAjayi/ocluso/internal/keyring"
)

// Each shell asks `ocluso _complete WORD...` what can come next, so there is
// one list, and it is the help text: a command documented there completes.

var completionScripts = map[string]string{
	"zsh": `#compdef ocluso
# Put this in ~/.zshrc, after compinit:  eval "$(ocluso completion zsh)"
_ocluso() {
  local -a found
  found=("${(@f)$(ocluso _complete "${(@)words[2,CURRENT]}" 2>/dev/null)}")
  found=(${found:#})
  if (( $#found )); then compadd -a found; else _files; fi
}
if [ "${funcstack[1]}" = _ocluso ]; then _ocluso "$@"; elif (( $+functions[compdef] )); then compdef _ocluso ocluso; fi
`,
	"bash": `# Put this in ~/.bashrc:  eval "$(ocluso completion bash)"
_ocluso() {
  local cur="${COMP_WORDS[COMP_CWORD]}" found
  found="$(ocluso _complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null)"
  COMPREPLY=($(compgen -W "$found" -- "$cur"))
}
complete -o default -F _ocluso ocluso
`,
	"fish": `# Run once:  ocluso completion fish > ~/.config/fish/completions/ocluso.fish
function __ocluso_complete
    set -l words (commandline -opc)
    set -l cur (commandline -ct)
    set -e words[1]
    set -l found (ocluso _complete $words "$cur" 2>/dev/null)
    if test (count $found) -gt 0
        printf '%s\n' $found
    else
        __fish_complete_path "$cur"
    end
end
complete -c ocluso -f -a '(__ocluso_complete)'
`,
}

func (a *App) cmdCompletion(in []string) error {
	if len(in) != 1 || completionScripts[in[0]] == "" {
		return usagef("usage: ocluso completion zsh|bash|fish\n  zsh:  add to ~/.zshrc, after compinit:  eval \"$(ocluso completion zsh)\"\n  bash: add to ~/.bashrc:  eval \"$(ocluso completion bash)\"\n  fish: ocluso completion fish > ~/.config/fish/completions/ocluso.fish")
	}
	a.printf("%s", completionScripts[in[0]])
	return nil
}

var (
	usageCommand = regexp.MustCompile(`^  ([a-z][a-z-]+)( .*)?$`)
	usageOption  = regexp.MustCompile(`(?:^|[\s\[(|])(--[a-z][a-z-]+)`)
)

// completionExtra is what the help text does not say in a form that can be read.
var completionExtra = map[string][]string{
	"add":      {"--stdin", "--from-env", "--from-rc", "--store", "--note", "--force"},
	"rotate":   {"--check", "--expires", "--force"},
	"backend":  {"set"},
	"project":  {"init", "check", "show"},
	"shims":    {"list", "sync", "add", "rm"},
	"mcp-keys": {"move", "approve"},
	"run":      {"-t", "-e", "--no-project", "--clean-env"},
	"untrust":  nil, "unmap": nil, "aws-profiles": nil, "help": nil, "version": nil,
	"completion": {"zsh", "bash", "fish"},
}

// nameCommands take the name of a stored token; so does any command whose
// help line starts with NAME.
var nameCommands = map[string]bool{"unmap": true, "project": true, "migrate": true, "use": true}

// usageWords reads the help text: every command with its options and
// subcommands, and which commands take a token name.
func usageWords() (words map[string][]string, named map[string]bool) {
	words, named = map[string][]string{}, map[string]bool{}
	cmd := ""
	add := func(c string, l ...string) {
		if words[c] == nil {
			words[c] = []string{}
		}
		for _, w := range l {
			if !contains(words[c], w) {
				words[c] = append(words[c], w)
			}
		}
	}
	for _, line := range strings.Split(usage, "\n") {
		if !strings.HasPrefix(line, "  ") {
			cmd = ""
			continue
		}
		if m := usageCommand.FindStringSubmatch(line); m != nil {
			cmd = m[1]
			add(cmd)
			if synopsis, _, _ := strings.Cut(strings.TrimSpace(m[2]), "  "); strings.HasPrefix(strings.TrimLeft(synopsis, "["), "NAME") && cmd != "add" {
				named[cmd] = true
			}
		}
		if cmd != "" {
			for _, m := range usageOption.FindAllStringSubmatch(line, -1) {
				add(cmd, m[1])
			}
		}
	}
	for c, l := range completionExtra {
		add(c, l...)
	}
	for c := range nameCommands {
		named[c] = true
	}
	add("edit", words["add"]...)
	return words, named
}

// cmdComplete prints what can stand in place of the last word, one per line.
// Nothing means: a file, or the shell's own idea.
func (a *App) cmdComplete(in []string) {
	for _, w := range a.complete(in) {
		a.printf("%s\n", w)
	}
}

func (a *App) complete(in []string) []string {
	words, named := usageWords()
	if len(in) <= 1 {
		out := make([]string, 0, len(words))
		for c := range words {
			out = append(out, c)
		}
		sort.Strings(out)
		return out
	}
	cmd, before, cur := in[0], in[1:len(in)-1], in[len(in)-1]
	if contains(before, "--") {
		return nil // the command to run
	}
	last := ""
	if len(before) > 0 {
		last = before[len(before)-1]
	}
	switch {
	case last == "-t" || last == "--token" || last == "--with":
		return a.tokenNames()
	case last == "--provider":
		return checks.Providers
	}
	var opts, rest []string
	for _, w := range words[cmd] {
		if strings.HasPrefix(w, "-") {
			opts = append(opts, w)
		} else {
			rest = append(rest, w)
		}
	}
	if strings.HasPrefix(cur, "-") {
		sort.Strings(opts)
		return opts
	}
	if len(before) == 0 && len(rest) > 0 {
		return rest
	}
	if named[cmd] {
		return a.tokenNames()
	}
	if cur == "" {
		sort.Strings(opts)
		return opts
	}
	return nil
}

// tokenNames come from the metadata; the keychain is not touched. The shell
// evaluates what it gets, so only plain names pass.
func (a *App) tokenNames() []string {
	f, err := a.load()
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range f.Tokens {
		if keyring.ValidateName(t.Name) == nil {
			out = append(out, t.Name)
		}
	}
	return out
}
