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

ensure_just() {
    if command -v just >/dev/null 2>&1; then
        return 0
    fi
    if [ "$(uname -s)" = "Darwin" ] && command -v brew >/dev/null 2>&1; then
        brew install just
        return 0
    fi
    if command -v curl >/dev/null 2>&1 && command -v bash >/dev/null 2>&1; then
        mkdir -p "$HOME/.local/bin"
        curl --proto '=https' --tlsv1.2 -sSf https://just.systems/install.sh | bash -s -- --to "$HOME/.local/bin"
        add_path_if_exists "$HOME/.local/bin"
        return 0
    fi
    install_pkg just just just just just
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
    # Prefer SSH first when GitHub SSH keys are already configured, then fall back to gh / HTTPS.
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

main() {
    add_path_if_exists "/opt/homebrew/bin"
    add_path_if_exists "/usr/local/go/bin"
    add_path_if_exists "$HOME/.local/bin"
    add_path_if_exists "$HOME/.cargo/bin"
    add_path_if_exists "$HOME/go/bin"
    export PATH

    install_pkg git git git git git
    ensure_just
    install_pkg go go golang-go go golang

    DOT_REPO=${DOT_REPO:-Zhaoyikaiii/dot}
    DOT_DIR=${DOT_DIR:-"$HOME/workspace/dot"}
    DOT_BIN_DIR=${DOT_BIN_DIR:-"$HOME/.local/bin"}
    VALUES_REPO=${DOT_VALUES_REPO:-}

    if [ -z "$VALUES_REPO" ] && [ "${DOT_SKIP_BOOTSTRAP:-}" != 1 ] && [ "${DOT_NONINTERACTIVE:-}" != 1 ] && [ -r /dev/tty ]; then
        printf 'Private dots.values Git URL (SSH, e.g. git@github.com:Zhaoyikaiii/dots.values.git; Enter to skip): ' >/dev/tty
        IFS= read -r VALUES_REPO </dev/tty || VALUES_REPO=''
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
    CGO_ENABLED=0 go build -o "${DOT_BIN_DIR}/dots" ./cmd/dots
    printf 'Installed %s/dots\n' "$DOT_BIN_DIR"
    case ":${PATH}:" in
        *":$DOT_BIN_DIR:"*) ;;
        *) printf 'Add %s to PATH in your shell profile to run dots anywhere.\n' "$DOT_BIN_DIR" >&2 ;;
    esac

    if [ "${DOT_SKIP_BOOTSTRAP:-}" != 1 ]; then
        # The CLI resolves DOT_REPO as a local checkout.
        if [ -n "$VALUES_REPO" ]; then
            DOT_REPO="$PWD" "${DOT_BIN_DIR}/dots" bootstrap --values-repo "$VALUES_REPO"
        else
            DOT_REPO="$PWD" "${DOT_BIN_DIR}/dots" bootstrap
        fi
    fi
}

main
