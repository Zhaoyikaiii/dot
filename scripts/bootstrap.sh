#!/bin/sh
set -eu

add_path_if_exists() {
    if [ -d "$1" ]; then
        case ":${PATH}:" in
            *":$1:"*) ;;
            *) PATH="$1:${PATH}" ;;
        esac
    fi
}

default_gateway() {
    if [ "$(uname -s)" = "Darwin" ] && command -v route >/dev/null 2>&1; then
        route -n get default 2>/dev/null | awk '/gateway:/{print $2; exit}'
    elif command -v ip >/dev/null 2>&1; then
        ip route show default 2>/dev/null | awk '/default/{print $3; exit}'
    fi
}

ensure_bootstrap_proxy() {
    if [ -n "${HTTPS_PROXY:-${https_proxy:-${HTTP_PROXY:-${http_proxy:-}}}}" ]; then
        return 0
    fi
    if command -v curl >/dev/null 2>&1 && curl -fsSI --max-time 3 https://github.com >/dev/null 2>&1; then
        return 0
    fi
    gw=$(default_gateway || true)
    for host in 127.0.0.1 $gw; do
        [ -n "$host" ] || continue
        for port in 7897 7890 1082 6152 10808 10809; do
            if command -v nc >/dev/null 2>&1 && nc -z -w 1 "$host" "$port" >/dev/null 2>&1; then
                url="http://${host}:${port}"
                HTTP_PROXY="$url"
                HTTPS_PROXY="$url"
                http_proxy="$url"
                https_proxy="$url"
                export HTTP_PROXY HTTPS_PROXY http_proxy https_proxy
                printf 'Detected proxy: %s\n' "$url"
                return 0
            fi
        done
    done
}

install_pkg() {
    tool=$1
    brew_pkg=$2
    apt_pkg=$3
    pacman_pkg=$4
    dnf_pkg=$5

    if command -v "$tool" >/dev/null 2>&1; then
        return 0
    fi

    if [ "$(uname -s)" = "Darwin" ] && command -v brew >/dev/null 2>&1; then
        printf 'Installing %s via Homebrew...\n' "$tool"
        brew install "$brew_pkg"
        return 0
    fi
    if command -v apt-get >/dev/null 2>&1; then
        printf 'Installing %s via apt-get...\n' "$tool"
        sudo apt-get update && sudo apt-get install -y "$apt_pkg"
        return 0
    fi
    if command -v pacman >/dev/null 2>&1; then
        printf 'Installing %s via pacman...\n' "$tool"
        sudo pacman -S --noconfirm --needed "$pacman_pkg"
        return 0
    fi
    if command -v dnf >/dev/null 2>&1; then
        printf 'Installing %s via dnf...\n' "$tool"
        sudo dnf install -y "$dnf_pkg"
        return 0
    fi

    printf 'Install %s and add it to PATH before running this installer.\n' "$tool" >&2
    exit 1
}

test_github_ssh() {
    command -v ssh >/dev/null 2>&1 || return 1
    out=$(ssh -T -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o ConnectTimeout=8 git@github.com 2>&1 || true)
    case "$out" in
        *"successfully authenticated"*) return 0 ;;
        *) return 1 ;;
    esac
}

copy_clipboard() {
    if command -v pbcopy >/dev/null 2>&1; then
        pbcopy < "$1" && return 0
    elif command -v wl-copy >/dev/null 2>&1; then
        wl-copy < "$1" && return 0
    elif command -v xclip >/dev/null 2>&1; then
        xclip -selection clipboard < "$1" && return 0
    fi
    return 1
}

ensure_github_ssh() {
    if test_github_ssh; then
        printf 'GitHub SSH authentication verified.\n'
        return 0
    fi
    if [ "${DOT_NONINTERACTIVE:-}" = 1 ] || [ ! -r /dev/tty ] || ! command -v ssh-keygen >/dev/null 2>&1; then
        return 1
    fi

    ssh_dir="$HOME/.ssh"
    key_path="$ssh_dir/id_ed25519"
    pub_path="${key_path}.pub"
    mkdir -p "$ssh_dir"
    chmod 700 "$ssh_dir"
    if [ ! -f "$pub_path" ]; then
        printf 'Generating new SSH key at %s...\n' "$key_path"
        ssh-keygen -t ed25519 -f "$key_path" -N "" -C "${USER:-user}@$(hostname)"
    fi

    copied=""
    if copy_clipboard "$pub_path"; then
        copied=" (copied to clipboard)"
    fi

    printf '\n=== GitHub SSH Key Setup ===\n' >/dev/tty
    printf 'Your public key%s:\n' "$copied" >/dev/tty
    cat "$pub_path" >/dev/tty
    printf '\nAdd it at: https://github.com/settings/ssh/new\n' >/dev/tty

    while true; do
        printf "Press Enter after adding the key to GitHub (or type 'skip' to continue without SSH): " >/dev/tty
        IFS= read -r reply </dev/tty || return 1
        case "$reply" in
            skip|s|none) return 1 ;;
        esac
        if test_github_ssh; then
            printf 'GitHub SSH authentication verified.\n' >/dev/tty
            return 0
        fi
        printf 'GitHub SSH check failed. Verify the key was added, then press Enter to retry or type skip.\n' >/dev/tty
    done
}

read_repo_selection() {
    label=$1
    env_val=$2
    default_url=$3
    case "$env_val" in
        skip|none) printf ''; return 0 ;;
        ?*) printf '%s' "$env_val"; return 0 ;;
    esac
    if [ "${DOT_SKIP_BOOTSTRAP:-}" = 1 ]; then
        printf ''
        return 0
    fi
    if [ "${DOT_NONINTERACTIVE:-}" = 1 ] || [ ! -r /dev/tty ]; then
        printf '%s' "$default_url"
        return 0
    fi
    printf "%s [%s] (Enter for default, 'skip' to skip): " "$label" "$default_url" >/dev/tty
    IFS= read -r input_val </dev/tty || input_val=''
    case "$input_val" in
        '') printf '%s' "$default_url" ;;
        skip|none) printf '' ;;
        *) printf '%s' "$input_val" ;;
    esac
}

clone_dot_repo() {
    slug=$1
    dest=$2
    case "$slug" in
        git@*|ssh://*|http://*|https://*)
            git clone "$slug" "$dest"
            return 0
            ;;
    esac
    if git clone "git@github.com:${slug}.git" "$dest"; then
        return 0
    fi
    rm -rf "$dest"
    if command -v gh >/dev/null 2>&1 && gh repo clone "$slug" "$dest"; then
        return 0
    fi
    rm -rf "$dest"
    git clone "https://github.com/${slug}.git" "$dest"
}

github_slug() {
    case "$1" in
        git@github.com:*)
            s=${1#git@github.com:}
            printf '%s' "${s%.git}"
            ;;
        https://github.com/*|http://github.com/*)
            s=${1#*github.com/}
            printf '%s' "${s%.git}"
            ;;
        */*)
            case "$1" in
                *:*|*' '*) printf '' ;;
                *) printf '%s' "${1%.git}" ;;
            esac
            ;;
        *) printf '' ;;
    esac
}

sha256_file() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    fi
}

install_release_binary() {
    slug=$1
    bin_dir=$2
    [ -n "$slug" ] || return 1
    [ "${DOT_BUILD_FROM_SOURCE:-}" != 1 ] || return 1
    command -v curl >/dev/null 2>&1 || return 1
    command -v tar >/dev/null 2>&1 || return 1

    case "$(uname -s)" in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) return 1 ;;
    esac
    case "$(uname -m)" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) return 1 ;;
    esac

    if [ -n "${DOT_VERSION:-}" ]; then
        tag=$DOT_VERSION
    else
        tag=$(curl -fsSL --max-time 15 "https://api.github.com/repos/${slug}/releases/latest" 2>/dev/null |
            sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1 || true)
    fi
    [ -n "$tag" ] || return 1

    asset="dots-${tag}-${os}-${arch}.tar.gz"
    base="https://github.com/${slug}/releases/download/${tag}"
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT

    printf 'Downloading prebuilt %s...\n' "$asset"
    if ! curl -fsSL --max-time 60 "${base}/${asset}" -o "${tmp}/${asset}"; then
        rm -rf "$tmp"
        trap - EXIT
        return 1
    fi
    if curl -fsSL --max-time 15 "${base}/SHA256SUMS" -o "${tmp}/SHA256SUMS" 2>/dev/null; then
        want=$(awk -v f="$asset" '$2 == f || $2 == ("*" f) {print $1; exit}' "${tmp}/SHA256SUMS")
        got=$(sha256_file "${tmp}/${asset}")
        if [ -n "$want" ] && [ -n "$got" ] && [ "$want" != "$got" ]; then
            printf 'SHA256 mismatch for %s (expected %s, got %s)\n' "$asset" "$want" "$got" >&2
            rm -rf "$tmp"
            trap - EXIT
            return 1
        fi
    fi
    if ! tar -xzf "${tmp}/${asset}" -C "$tmp" dots; then
        rm -rf "$tmp"
        trap - EXIT
        return 1
    fi
    install -m 755 "${tmp}/dots" "${bin_dir}/dots"
    rm -rf "$tmp"
    trap - EXIT
    printf 'Installed prebuilt dots %s (%s/%s) to %s/dots\n' "$tag" "$os" "$arch" "$bin_dir"
    return 0
}

main() {
    add_path_if_exists "/opt/homebrew/bin"
    add_path_if_exists "/usr/local/go/bin"
    add_path_if_exists "$HOME/.local/bin"
    add_path_if_exists "$HOME/.cargo/bin"
    add_path_if_exists "$HOME/go/bin"
    export PATH

    ensure_bootstrap_proxy
    install_pkg git git git git git

    DOT_REPO=${DOT_REPO:-Zhaoyikaiii/dot}
    DOT_DIR=${DOT_DIR:-"$HOME/workspace/dot"}
    DOT_BIN_DIR=${DOT_BIN_DIR:-"$HOME/.local/bin"}

    RULES_REPO=$(read_repo_selection 'Agent rules Git URL' "${DOT_RULES_REPO:-}" 'git@github.com:Zhaoyikaiii/dots.rules.git')
    VALUES_REPO=$(read_repo_selection 'Private dots.values Git URL' "${DOT_VALUES_REPO:-}" 'git@github.com:Zhaoyikaiii/dots.values.git')

    if [ -n "$RULES_REPO" ] || [ -n "$VALUES_REPO" ]; then
        ensure_github_ssh || true
    fi

    if [ -e "$DOT_DIR/.git" ]; then
        git -C "$DOT_DIR" pull --ff-only
    else
        mkdir -p "$(dirname "$DOT_DIR")"
        clone_dot_repo "$DOT_REPO" "$DOT_DIR"
    fi

    mkdir -p "$DOT_BIN_DIR"
    DOT_BIN_DIR=$(CDPATH='' cd "$DOT_BIN_DIR" && pwd)
    CDPATH='' cd "$DOT_DIR"

    slug=$(github_slug "$DOT_REPO")
    if ! install_release_binary "$slug" "$DOT_BIN_DIR"; then
        printf 'Falling back to building dots from source...\n'
        install_pkg go go golang-go go golang
        CGO_ENABLED=0 GOPROXY="${GOPROXY:-https://proxy.golang.org,https://goproxy.cn,direct}" go build -o "${DOT_BIN_DIR}/dots" ./cmd/dots
        printf 'Built and installed %s/dots\n' "$DOT_BIN_DIR"
    fi

    case ":${PATH}:" in
        *":$DOT_BIN_DIR:"*) ;;
        *) printf 'Add %s to PATH in your shell profile to run dots anywhere.\n' "$DOT_BIN_DIR" >&2 ;;
    esac

    if [ "${DOT_SKIP_BOOTSTRAP:-}" != 1 ]; then
        # The CLI resolves DOT_REPO as a local checkout.
        set -- bootstrap
        if [ -n "$RULES_REPO" ]; then
            set -- "$@" --rules-repo "$RULES_REPO"
        fi
        if [ -n "$VALUES_REPO" ]; then
            set -- "$@" --values-repo "$VALUES_REPO"
        fi
        DOT_REPO="$PWD" "${DOT_BIN_DIR}/dots" "$@"
    fi
}

main
