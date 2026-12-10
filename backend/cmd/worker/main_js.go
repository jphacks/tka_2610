//go:build js && wasm

// Command worker exposes memoria's Go API to a Cloudflare Durable Object.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strconv"
	"syscall/js"

	"memoria/api"
)

func jsBytes(b []byte) js.Value {
	a := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(a, b)
	return a
}
func fromBytes(a js.Value) []byte {
	b := make([]byte, a.Get("byteLength").Int())
	js.CopyBytesToGo(b, a)
	return b
}

type jsResult struct {
	value js.Value
	err   error
}

func await(p js.Value) (js.Value, error) {
	ch := make(chan jsResult, 1)
	ok := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- jsResult{value: a[0]}; return nil })
	fail := js.FuncOf(func(_ js.Value, a []js.Value) any { ch <- jsResult{err: errors.New(a[0].String())}; return nil })
	defer ok.Release()
	defer fail.Release()
	p.Call("then", ok, fail)
	r := <-ch
	return r.value, r.err
}

type bodyStream struct {
	reader  js.Value
	pending *bytes.Reader
	done    bool
}

func (b *bodyStream) Read(p []byte) (int, error) {
	for b.pending == nil || b.pending.Len() == 0 {
		if b.done || !b.reader.Truthy() {
			return 0, io.EOF
		}
		row, e := await(b.reader.Call("read"))
		if e != nil {
			return 0, e
		}
		if row.Get("done").Bool() {
			b.done = true
			return 0, io.EOF
		}
		b.pending = bytes.NewReader(fromBytes(row.Get("value")))
	}
	return b.pending.Read(p)
}
func (b *bodyStream) Close() error {
	if !b.done && b.reader.Truthy() {
		b.reader.Call("cancel")
	}
	b.done = true
	return nil
}
func work(host, input js.Value) (any, error) {
	driver := durableDB{host}
	db := sql.OpenDB(driver)
	defer db.Close()
	s := api.Server{DB: db, SQLite: true, GeminiKey: host.Get("geminiKey").String(), Atomic: driver.atomic}
	if model := host.Get("geminiModel"); model.Type() == js.TypeString {
		value := model.String()
		s.GeminiModel = &value
	}
	var models struct {
		Museum *string           `json:"museum_model_url"`
		Rooms  map[string]string `json:"rooms"`
	}
	if e := json.Unmarshal([]byte(host.Get("models").String()), &models); e != nil {
		return nil, e
	}
	s.MuseumURL, s.RoomURLs = models.Museum, models.Rooms
	s.ReadAsset = func(ctx context.Context, path string) ([]byte, error) {
		v, e := await(host.Call("asset", path))
		if e != nil {
			return nil, e
		}
		return fromBytes(v), nil
	}
	if input.Type() == js.TypeString {
		return nil, s.StartCloud(context.Background(), []byte(input.String()))
	}
	body := &bodyStream{reader: input.Get("reader")}
	defer body.Close()
	req, e := http.NewRequest(input.Get("method").String(), input.Get("url").String(), body)
	if e != nil {
		return nil, e
	}
	headers := input.Get("headers")
	for i := range headers.Length() {
		p := headers.Index(i)
		req.Header.Add(p.Index(0).String(), p.Index(1).String())
	}
	if v := req.Header.Get("Content-Length"); v != "" {
		n, e := strconv.ParseInt(v, 10, 64)
		if e == nil {
			req.ContentLength = n
		}
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	out := []any{}
	for k, vs := range w.Header() {
		for _, v := range vs {
			out = append(out, []any{k, v})
		}
	}
	return map[string]any{"status": w.Code, "headers": out, "body": jsBytes(w.Body.Bytes())}, nil
}
func main() {
	// Leave space for the JavaScript host, compiled module and streaming request
	// buffers within the Durable Object's 128 MiB isolate limit.
	debug.SetMemoryLimit(64 << 20)

	handle := js.FuncOf(func(_ js.Value, args []js.Value) any {
		host, input := args[0], args[1]
		executor := js.FuncOf(func(_ js.Value, callbacks []js.Value) any {
			resolve, reject := callbacks[0], callbacks[1]
			go func() {
				defer func() {
					if x := recover(); x != nil {
						reject.Invoke(js.Global().Get("Error").New(fmt.Sprint(x)))
					}
				}()
				result, e := work(host, input)
				if e != nil {
					reject.Invoke(js.Global().Get("Error").New(e.Error()))
					return
				}
				resolve.Invoke(result)
			}()
			return nil
		})
		defer executor.Release()
		return js.Global().Get("Promise").New(executor)
	})
	js.Global().Set("memoriaWorker", handle)
	select {}
}
