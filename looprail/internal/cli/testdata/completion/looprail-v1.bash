# bash completion for looprail: source it, or install it as
# share/bash-completion/completions/looprail.
_looprail() {
    local IFS=$'\n'
    COMPREPLY=($(looprail __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null))
}
complete -o default -F _looprail looprail
