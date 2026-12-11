#!/bin/sh

set -eu

if [ "$(uname -s)" != "Darwin" ]; then
    echo "qterm memory maintenance: this script is for macOS only" >&2
    exit 1
fi

usage() {
    echo "Usage: $0 [--cli PATH] [--handshake PATH]" >&2
}

script_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
cli_path="$script_dir/qterm-cli"
handshake_path=

while [ "$#" -gt 0 ]; do
    case "$1" in
        --cli)
            if [ "$#" -lt 2 ] || [ -z "$2" ]; then
                echo "qterm memory maintenance: --cli requires a path" >&2
                usage
                exit 1
            fi
            cli_path=$2
            shift 2
            ;;
        --cli=*)
            cli_path=${1#--cli=}
            if [ -z "$cli_path" ]; then
                echo "qterm memory maintenance: --cli requires a path" >&2
                usage
                exit 1
            fi
            shift
            ;;
        --handshake)
            if [ "$#" -lt 2 ] || [ -z "$2" ]; then
                echo "qterm memory maintenance: --handshake requires a path" >&2
                usage
                exit 1
            fi
            handshake_path=$2
            shift 2
            ;;
        --handshake=*)
            handshake_path=${1#--handshake=}
            if [ -z "$handshake_path" ]; then
                echo "qterm memory maintenance: --handshake requires a path" >&2
                usage
                exit 1
            fi
            shift
            ;;
        --help|-h)
            usage
            exit 0
            ;;
        *)
            echo "qterm memory maintenance: unknown argument: $1" >&2
            usage
            exit 1
            ;;
    esac
done

if [ ! -f "$cli_path" ] || [ ! -x "$cli_path" ]; then
    echo "qterm memory maintenance: qterm-cli was not found or is not executable: $cli_path" >&2
    exit 2
fi

if [ -n "$handshake_path" ]; then
    exec "$cli_path" --json --handshake "$handshake_path" memory collect
fi
exec "$cli_path" --json memory collect
