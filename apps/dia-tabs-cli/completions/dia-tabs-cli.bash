# 탭·프로필·창 후보는 dia-tabs-cli __complete 가 Dia 에서 읽어 「값<탭>설명」으로 낸다.
_dia_tabs_cli_candidates() {
  dia-tabs-cli __complete "$1" 2>/dev/null | cut -f1
}

_dia_tabs_cli() {
  local cur prev cmd i nargs=0
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  local IFS=$'\n'
  if [[ "${COMP_WORDS[0]##*/}" == dia-tabs-browser ]]; then
    [[ "$cur" != -* ]] || COMPREPLY=($(compgen -W "--version" -- "$cur"))
    return
  fi
  if ((COMP_CWORD == 1)); then
    COMPREPLY=($(compgen -W $'list\nfind\ndupes\ngroup\nsnapshot\ndiff\nexport\nclose\nopen\nmove\nfocus\nset-url\nwindow\nbrowse\n--help\n--version' -- "$cur"))
    return
  fi
  cmd="${COMP_WORDS[1]}"
  case "$prev" in
    --by)
      COMPREPLY=($(compgen -W $'domain\nwindow\nprofile' -- "$cur"))
      return
      ;;
    --keep) return ;;
    --profile)
      COMPREPLY=($(compgen -W "$(_dia_tabs_cli_candidates profiles)" -- "$cur"))
      return
      ;;
  esac
  for ((i = 2; i < COMP_CWORD; i++)); do
    case "${COMP_WORDS[i]}" in
      --profile | --by | --keep) ((i++)) ;;
      --*) ;;
      *) ((nargs++)) ;;
    esac
  done
  if [[ "$cur" == --* ]]; then
    case "$cmd" in
      group) COMPREPLY=($(compgen -W "--by" -- "$cur")) ;;
      snapshot) COMPREPLY=($(compgen -W "--keep" -- "$cur")) ;;
      export) COMPREPLY=($(compgen -W "--md" -- "$cur")) ;;
      close | focus | set-url | window) COMPREPLY=($(compgen -W "--yes" -- "$cur")) ;;
      open | move) COMPREPLY=($(compgen -W $'--yes\n--profile' -- "$cur")) ;;
    esac
    return
  fi
  case "$cmd:$nargs" in
    close:* | move:0 | focus:0 | set-url:0)
      COMPREPLY=($(compgen -W "$(_dia_tabs_cli_candidates tabs)" -- "$cur"))
      ;;
    window:0) COMPREPLY=($(compgen -W "$(_dia_tabs_cli_candidates windows)" -- "$cur")) ;;
    window:1) COMPREPLY=($(compgen -W $'minimized\nzoomed\nvisible' -- "$cur")) ;;
    window:2) COMPREPLY=($(compgen -W $'true\nfalse' -- "$cur")) ;;
    diff:0) COMPREPLY=($(compgen -f -- "$cur")) ;;
  esac
}
complete -o default -F _dia_tabs_cli dia-tabs-cli dia-tabs-browser
