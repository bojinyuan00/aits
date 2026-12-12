#!/bin/sh
set -eu
cd "$(dirname "$0")"
export GOTOOLCHAIN=local GOBIN="$PWD/.tools"
test "$(go env GOVERSION)" = go1.27.5 || { echo "expected go1.27.5" >&2; exit 1; }

# 检查内嵌模块版本，避免误用 PATH 中的同名工具。
tool_version() {
    go version -m "$1" 2>/dev/null | awk -v m="$2" '$1=="mod" && $2==m {print $3}'
}

ensure_tool() {
    bin="$GOBIN/$1"
    if [ ! -x "$bin" ] || [ "$(tool_version "$bin" "$2")" != "$3" ]; then
        go install "$2/cmd/$1@$3"
    fi
    test "$(tool_version "$bin" "$2")" = "$3"
    echo "$1 $3"
}
ensure_tool goimports golang.org/x/tools v0.54.0
ensure_tool golangci-lint github.com/golangci/golangci-lint/v2 v2.16.0

files=$("$GOBIN/goimports" -local github.com/bojinyuan00/aits/backend -l cmd internal)
if [ -n "$files" ]; then
    printf 'format required:\n%s\n' "$files" >&2
    exit 1
fi
go vet ./...
"$GOBIN/golangci-lint" run ./...
CGO_ENABLED=1 go test -race ./...
