package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bojinyuan00/aits/backend/internal/app"
	"github.com/bojinyuan00/aits/backend/internal/config"
)

func Execute(ctx context.Context, args []string) (int, error) {
	if len(args) < 2 || (args[0] != "key" && args[0] != "request") {
		return 0, runService(ctx, args)
	}
	flags := flag.NewFlagSet("aits", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var asJSON bool
	var name string
	var wait time.Duration
	var id int64
	invalid := errors.New("invalid management command")
	command := args[0] + " " + args[1]
	switch command {
	case "key create":
		flags.BoolVar(&asJSON, "json", false, "")
		flags.StringVar(&name, "name", "", "")
		if flags.Parse(args[2:]) != nil || !asJSON || strings.TrimSpace(name) == "" || flags.NArg() != 0 {
			return 1, invalid
		}
	case "key revoke":
		if len(args) != 3 {
			return 1, invalid
		}
		var err error
		id, err = strconv.ParseInt(args[2], 10, 64)
		if err != nil || id <= 0 {
			return 1, invalid
		}
	case "request show":
		flags.BoolVar(&asJSON, "json", false, "")
		flags.DurationVar(&wait, "wait", 0, "")
		if flags.Parse(args[2:]) != nil || !asJSON || flags.NArg() != 1 || wait < 0 {
			return 1, invalid
		}
	default:
		return 1, invalid
	}
	dsn, err := config.DatabaseURL()
	if err != nil {
		return 1, err
	}
	ctx, cancel := context.WithTimeout(ctx, wait+15*time.Second)
	defer cancel()
	admin, err := app.OpenAdmin(ctx, dsn)
	if err != nil {
		return 1, err
	}
	defer admin.Close()
	out := json.NewEncoder(os.Stdout)
	switch command {
	case "key create":
		id, key, err := admin.CreateKey(ctx, name)
		if err != nil {
			return 1, err
		}
		return 0, out.Encode(map[string]any{"id": id, "key": key})
	case "key revoke":
		return 0, admin.RevokeKey(ctx, id)
	default:
		data, code, err := admin.Show(ctx, flags.Arg(0), wait)
		if err != nil {
			return 1, err
		}
		return code, out.Encode(data)
	}
}
