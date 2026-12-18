// The operations that receive a file (multipart/form-data): the parts that reach the wire, each way to give the file,
// the Idempotency-Key and the retries. Nothing here runs when the document has no such operation.

package myle_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	myle "github.com/myleapp/myle-go"
)

// uploadParams builds the params of an upload operation from its fixture: File holds the fixture's bytes, the other
// members are its text fields.
func uploadParams(t *testing.T, op fixtureOp, pt reflect.Type) reflect.Value {
	t.Helper()
	p := reflect.New(pt.Elem())
	p.Elem().FieldByName(goName(op.Upload.FileField)).Set(reflect.ValueOf(myle.FileFromBytes(op.Upload.Base64, "")))
	fields, _ := json.Marshal(op.Upload.Fields)
	fillQuery(t, op, p, fields)
	return p
}

// setFile builds params whose File is file, and nothing else.
func setFile(op fixtureOp, pt reflect.Type, file *myle.FileUpload) reflect.Value {
	p := reflect.New(pt.Elem())
	p.Elem().FieldByName(goName(op.Upload.FileField)).Set(reflect.ValueOf(file))
	return p
}

// call invokes the operation's method with the given params (nil: no params).
func callWith(t *testing.T, c *myle.Client, op fixtureOp, p func(reflect.Type) reflect.Value, opts ...myle.RequestOption) []reflect.Value {
	t.Helper()
	m := target(t, c, op).MethodByName(goName(op.Call.Method))
	mt := m.Type()
	args := []reflect.Value{reflect.ValueOf(context.Background())}
	for _, id := range op.Call.IDs {
		args = append(args, reflect.ValueOf(id))
	}
	args = append(args, p(mt.In(len(args))))
	for _, o := range opts {
		args = append(args, reflect.ValueOf(o))
	}
	if len(opts) == 0 {
		return m.Call(args)
	}
	return m.CallSlice(append(args[:len(args)-len(opts)], reflect.ValueOf(opts)))
}

type part struct {
	name, filename, contentType string
	data                        []byte
}

func partsOf(t *testing.T, r received) []part {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		t.Fatalf("Content-Type %q", r.Header.Get("Content-Type"))
	}
	reader := multipart.NewReader(bytes.NewReader(r.Raw), params["boundary"])
	var out []part
	for {
		p, err := reader.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(p)
		out = append(out, part{p.FormName(), p.FileName(), p.Header.Get("Content-Type"), data})
	}
}

// assertUpload checks the multipart body against the fixture: the file's bytes, name and media type, each text field.
func assertUpload(t *testing.T, r received, op fixtureOp) {
	t.Helper()
	parts := partsOf(t, r)
	if len(parts) != len(op.Upload.Fields)+1 {
		t.Errorf("%d parts, want %d", len(parts), len(op.Upload.Fields)+1)
	}
	for _, p := range parts {
		if p.name == op.Upload.FileField {
			if !bytes.Equal(p.data, op.Upload.Base64) {
				t.Errorf("the file bytes differ")
			}
			if p.filename != op.Upload.Filename {
				t.Errorf("the file name %q, want %q", p.filename, op.Upload.Filename)
			}
			if p.contentType != "application/octet-stream" {
				t.Errorf("the file media type %q", p.contentType)
			}
			continue
		}
		want, ok := op.Upload.Fields[p.name]
		if !ok {
			t.Errorf("unexpected part %q", p.name)
			continue
		}
		var text string
		if json.Unmarshal(want, &text) != nil {
			text = string(want)
		}
		if string(p.data) != text || p.filename != "" {
			t.Errorf("part %s is %q (file name %q), want %q", p.name, p.data, p.filename, text)
		}
	}
	if r.Header.Get("Idempotency-Key") == "" {
		t.Errorf("no Idempotency-Key")
	}
}

func uploads() []fixtureOp {
	var out []fixtureOp
	for _, op := range fixtures.Operations {
		if op.Upload != nil {
			out = append(out, op)
		}
	}
	return out
}

func TestEveryKindOfFileSendsTheSameBytes(t *testing.T) {
	m := newMock(t)
	for _, op := range uploads() {
		dir := t.TempDir()
		path := filepath.Join(dir, "from-disk.bin")
		if err := os.WriteFile(path, op.Upload.Base64, 0o600); err != nil {
			t.Fatal(err)
		}
		opened, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer opened.Close()
		kinds := map[string]struct {
			file *myle.FileUpload
			name string
		}{
			"path":           {myle.FileFromPath(path), "from-disk.bin"},
			"bytes":          {myle.FileFromBytes(op.Upload.Base64, "given.bin"), "given.bin"},
			"nameless bytes": {myle.FileFromBytes(op.Upload.Base64, ""), "file"},
			"reader":         {myle.FileFromReader(bytes.NewReader(op.Upload.Base64), "r.bin"), "r.bin"},
			"file":           {myle.FileFromReader(opened, ""), "from-disk.bin"},
		}
		for kind, k := range kinds {
			t.Run(op.ID+"/"+kind, func(t *testing.T) {
				m.on(nil)
				pt := target(t, newClient(m), op).MethodByName(goName(op.Call.Method)).Type().In(len(op.Call.IDs) + 1)
				out := callWith(t, newClient(m, myle.WithMaxRetries(0)), op, func(reflect.Type) reflect.Value { return setFile(op, pt, k.file) })
				if err, _ := out[len(out)-1].Interface().(error); err != nil {
					t.Fatal(err)
				}
				for _, p := range partsOf(t, m.received()[0]) {
					if p.name == op.Upload.FileField {
						if !bytes.Equal(p.data, op.Upload.Base64) || p.filename != k.name || p.contentType != "application/octet-stream" {
							t.Errorf("got %q %q %d bytes", p.filename, p.contentType, len(p.data))
						}
					}
				}
			})
		}
	}
}

func TestAFilenameFieldNamesThePartAndTheContentTypeIsTheCallers(t *testing.T) {
	m := newMock(t)
	for _, op := range uploads() {
		m.on(nil)
		c := newClient(m)
		pt := target(t, c, op).MethodByName(goName(op.Call.Method)).Type().In(len(op.Call.IDs) + 1)
		p := setFile(op, pt, myle.FileFromBytes([]byte("x"), "own.txt").WithContentType("text/plain"))
		if f := p.Elem().FieldByName("Filename"); f.IsValid() {
			f.Set(reflect.ValueOf(myle.String("given.txt")))
		}
		callWith(t, c, op, func(reflect.Type) reflect.Value { return p })
		for _, got := range partsOf(t, m.received()[0]) {
			if got.name == op.Upload.FileField && (got.filename != "given.txt" || got.contentType != "text/plain") {
				t.Errorf("part %q %q", got.filename, got.contentType)
			}
		}
	}
}

func TestARetrySendsTheSameBytesAndKey(t *testing.T) {
	for _, op := range uploads() {
		m := newMock(t)
		m.on(func(r received, attempt int) *reply {
			if attempt == 1 {
				return &reply{Status: http.StatusServiceUnavailable, Body: envelope("core.unavailable", nil)}
			}
			return nil
		})
		c := newClient(m, myle.WithMaxRetries(1))
		pt := target(t, c, op).MethodByName(goName(op.Call.Method)).Type().In(len(op.Call.IDs) + 1)
		out := callWith(t, c, op, func(reflect.Type) reflect.Value {
			return setFile(op, pt, myle.FileFromReader(strings.NewReader(string(op.Upload.Base64)), "r.bin"))
		})
		if err, _ := out[len(out)-1].Interface().(error); err != nil {
			t.Fatal(err)
		}
		got := m.received()
		if len(got) != 2 {
			t.Fatalf("%d requests", len(got))
		}
		if got[0].Header.Get("Idempotency-Key") == "" || got[0].Header.Get("Idempotency-Key") != got[1].Header.Get("Idempotency-Key") {
			t.Errorf("keys %q %q", got[0].Header.Get("Idempotency-Key"), got[1].Header.Get("Idempotency-Key"))
		}
		for _, r := range got {
			for _, p := range partsOf(t, r) {
				if p.name == op.Upload.FileField && !bytes.Equal(p.data, op.Upload.Base64) {
					t.Errorf("the retry sent other bytes")
				}
			}
		}
	}
}

func TestAMissingFileIsRefusedBeforeAnyRequest(t *testing.T) {
	m := newMock(t)
	for _, op := range uploads() {
		m.on(nil)
		c := newClient(m)
		for name, p := range map[string]func(reflect.Type) reflect.Value{
			"nil params": func(pt reflect.Type) reflect.Value { return reflect.Zero(pt) },
			"no file":    func(pt reflect.Type) reflect.Value { return reflect.New(pt.Elem()) },
		} {
			out := callWith(t, c, op, p)
			err, _ := out[len(out)-1].Interface().(error)
			if err == nil || !strings.Contains(err.Error(), "file is required") {
				t.Errorf("%s: error %v", name, err)
			}
		}
		if n := len(m.received()); n != 0 {
			t.Errorf("%d requests sent", n)
		}
	}
}
