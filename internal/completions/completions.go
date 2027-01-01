package completions

import (
	"fmt"
	"sort"
	"strings"

	"github.com/ifokeev/open-software-factory/internal/harness"
	"github.com/ifokeev/open-software-factory/internal/scaffold"
	"github.com/ifokeev/open-software-factory/internal/spec"
)

// Generate returns a shell completion script for bash, zsh, or fish using `osf __complete`.
func Generate(shell string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(shell)) {
	case "bash":
		return bashScript, nil
	case "zsh":
		return zshScript, nil
	case "fish":
		return fishScript, nil
	default:
		return "", fmt.Errorf("unsupported shell %q (expected bash, zsh, or fish)", shell)
	}
}

// DynamicCandidates returns newline-friendly completion suggestions from the factory repository in dir.
func DynamicCandidates(kind, dir string) []string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "doctor-scopes":
		return []string{"all", "secrets", "providers", "artifacts", "ingress", "runtimes"}
	case "artifact-stores":
		tree, err := spec.LoadFactoryTree(dir)
		if err != nil {
			return nil
		}
		return spec.SortedKeys(tree.ArtifactStores)
	case "tools":
		return scaffold.SupportedTools()
	case "harnesses":
		cat := harness.Catalog()
		out := make([]string, 0, len(cat))
		for _, item := range cat {
			out = append(out, item.Name)
		}
		return out
	case "automations":
		tree, err := spec.LoadFactoryTree(dir)
		if err != nil {
			return nil
		}
		return spec.SortedKeys(tree.Automations)
	case "runtimes":
		tree, err := spec.LoadFactoryTree(dir)
		if err != nil {
			return nil
		}
		return spec.SortedKeys(tree.Runtimes)
	case "projects":
		tree, err := spec.LoadFactoryTree(dir)
		if err != nil {
			return nil
		}
		return spec.SortedKeys(tree.Factory.Projects)
	case "repos":
		tree, err := spec.LoadFactoryTree(dir)
		if err != nil {
			return nil
		}
		seen := make(map[string]struct{})
		var repos []string
		for _, p := range tree.Factory.Projects {
			if p.Repo != "" {
				if _, ok := seen[p.Repo]; !ok {
					seen[p.Repo] = struct{}{}
					repos = append(repos, p.Repo)
				}
			}
		}
		sort.Strings(repos)
		return repos
	default:
		return nil
	}
}

const bashScript = `# bash completion for osf
_osf_completions() {
  local cur prev cmd
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  cmd="${COMP_WORDS[1]}"

  local top_cmds="init upgrade validate compile doctor resolve-dispatch status harnesses runtime state dashboard mcp update completions version help"
  if [[ ${COMP_CWORD} -eq 1 ]]; then
    COMPREPLY=( $(compgen -W "${top_cmds}" -- "${cur}") )
    return 0
  fi

  case "${cmd}" in
    doctor)
      if [[ "${cur}" == -* ]]; then
        COMPREPLY=( $(compgen -W "--factory-dir --manifest --probe --local-shim --json" -- "${cur}") )
      else
        local scopes
        scopes="$(osf __complete doctor-scopes . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${scopes}" -- "${cur}") )
      fi
      ;;
    runtime)
      if [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "bootstrap status revoke" -- "${cur}") )
      elif [[ ${COMP_CWORD} -eq 3 ]]; then
        local rts
        rts="$(osf __complete runtimes . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${rts}" -- "${cur}") )
      fi
      ;;
    state)
      if [[ "${prev}" == "--store" ]]; then
        local stores
        stores="$(osf __complete artifact-stores . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${stores}" -- "${cur}") )
      elif [[ "${cur}" == -* ]]; then
        COMPREPLY=( $(compgen -W "--factory-dir --project --branch --state-dir --store --json" -- "${cur}") )
      elif [[ ${COMP_CWORD} -eq 2 ]]; then
        COMPREPLY=( $(compgen -W "list show reset" -- "${cur}") )
      elif [[ ${COMP_CWORD} -eq 3 ]]; then
        local autos
        autos="$(osf __complete automations . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${autos}" -- "${cur}") )
      fi
      ;;
    init|upgrade)
      if [[ "${prev}" == "--tool" ]]; then
        local tools
        tools="$(osf __complete tools . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${tools}" -- "${cur}") )
      fi
      ;;
    resolve-dispatch)
      if [[ "${prev}" == "--automation" ]]; then
        local autos
        autos="$(osf __complete automations . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${autos}" -- "${cur}") )
      elif [[ "${prev}" == "--repo" ]]; then
        local repos
        repos="$(osf __complete repos . 2>/dev/null)"
        COMPREPLY=( $(compgen -W "${repos}" -- "${cur}") )
      fi
      ;;
    completions)
      COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") )
      ;;
    help)
      COMPREPLY=( $(compgen -W "${top_cmds} --json" -- "${cur}") )
      ;;
  esac
}
complete -o default -F _osf_completions osf
`

const zshScript = `#compdef osf
_osf() {
  local -a top_cmds
  top_cmds=(
    'init:Scaffold a new starter factory repository'
    'upgrade:Refresh bundled agent skills, rules, and optional workflows'
    'validate:Validate osfs/0.1 specs and invariants'
    'compile:Compile deterministic Cloudflare ingress manifest'
    'doctor:Run read-only preflight checks (secrets, providers, artifacts, ingress, runtimes)'
    'resolve-dispatch:Validate dispatch inputs and print execution plan'
    'status:Inspect automations, UTC schedule, runs, and runtime health'
    'harnesses:List built-in coding CLI harness adapters'
    'runtime:Bootstrap, check status of, or revoke an isolated VM runtime'
    'state:Inspect or reset persistent cross-run automation state'
    'dashboard:Serve a local read-only Web UI for the factory repo'
    'mcp:Start a read-only stdio MCP server for coding agents'
    'update:Self-update osf from verified GitHub Release checksums'
    'completions:Print shell completion script'
    'version:Print CLI and spec version'
    'help:Show help or machine-readable JSON CLI schema'
  )
  if (( CURRENT == 2 )); then
    _describe 'command' top_cmds
    return
  fi
  case "$words[2]" in
    doctor)
      local -a scopes
      scopes=(${(f)"$(osf __complete doctor-scopes . 2>/dev/null)"})
      _describe 'scope' scopes
      ;;
    runtime)
      if (( CURRENT == 3 )); then
        local -a subs
        subs=('bootstrap' 'status' 'revoke')
        _describe 'subcommand' subs
      else
        local -a rts
        rts=(${(f)"$(osf __complete runtimes . 2>/dev/null)"})
        _describe 'runtime' rts
      fi
      ;;
    state)
      if (( CURRENT == 3 )); then
        local -a subs
        subs=('list' 'show' 'reset')
        _describe 'subcommand' subs
      else
        local -a autos
        autos=(${(f)"$(osf __complete automations . 2>/dev/null)"})
        _describe 'automation' autos
      fi
      ;;
    completions)
      local -a shells
      shells=('bash' 'zsh' 'fish')
      _describe 'shell' shells
      ;;
  esac
}
_osf "$@"
`

const fishScript = `# fish completion for osf
complete -c osf -f
set -l osf_cmds init upgrade validate compile doctor resolve-dispatch status harnesses runtime state dashboard mcp update completions version help
complete -c osf -n "not __fish_seen_subcommand_from $osf_cmds" -a "$osf_cmds"
complete -c osf -n "__fish_seen_subcommand_from doctor" -a "(osf __complete doctor-scopes . 2>/dev/null)"
complete -c osf -n "__fish_seen_subcommand_from runtime" -a "bootstrap status revoke (osf __complete runtimes . 2>/dev/null)"
complete -c osf -n "__fish_seen_subcommand_from state" -a "list show reset (osf __complete automations . 2>/dev/null)"
complete -c osf -n "__fish_seen_subcommand_from completions" -a "bash zsh fish"
`
