//go:build js && wasm

// Command cdlock-wasm runs cdlock's workflow check in a web page. It exposes
// one function, cdlockCheck(text, name), which returns the findings of
// `cdlock check -profile github` for that file as JSON. It is the same
// checker as the CLI (internal/check), it makes no network call, and the
// workflow never leaves the browser. cdlock.dev builds it with
//
//	GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o site/public/check/cdlock.wasm ./cmd/cdlock-wasm
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/aflock-ai/cdlock/internal/check"
	"github.com/aflock-ai/cdlock/internal/diag"
)

const maxWorkflow = 1 << 20 // the CLI's limit

type result struct {
	Findings []diag.Finding `json:"findings"`
	Error    string         `json:"error,omitempty"`
}

func run(_ js.Value, args []js.Value) any {
	var r result
	if len(args) < 1 || args[0].Type() != js.TypeString {
		r.Error = "cdlockCheck needs the workflow text"
	} else {
		name := "deploy.yml"
		if len(args) > 1 && args[1].Type() == js.TypeString && args[1].String() != "" {
			name = args[1].String()
		}
		text := args[0].String()
		if len(text) > maxWorkflow {
			r.Error = "workflow files are capped at 1 MiB"
		} else {
			_, fs := check.File(name, []byte(text), check.GitHub)
			r.Findings = fs
		}
	}
	if r.Findings == nil {
		r.Findings = []diag.Finding{}
	}
	out, _ := json.Marshal(r)
	return string(out)
}

func main() {
	js.Global().Set("cdlockCheck", js.FuncOf(run))
	js.Global().Call("dispatchEvent", js.Global().Get("Event").New("cdlock-ready"))
	select {}
}
