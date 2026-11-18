// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package registry

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strings"
)

type Test struct {
	*Registry
	URL *url.URL

	cancel context.CancelFunc
	ln     net.Listener
}

func NewTest(root string) *Test {
	r, err := New(root)
	if err != nil {
		panic(err)
	}

	return &Test{Registry: r}
}

func (t *Test) Start() {
	ln, err := net.Listen("tcp", "[::]:0")
	if err != nil {
		panic(err)
	}

	t.ln = ln

	u, err := url.Parse(fmt.Sprintf("http://%s", ln.Addr()))
	if err != nil {
		panic(err)
	}

	t.URL = u

	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel

	go func() {
		srv := NewServer(t.Registry)
		srv.Listener = ln
		_ = srv.Start(ctx)
	}()
}

func (t *Test) Image(repo, tag string) string {
	schemaless := strings.TrimPrefix(t.URL.String(), "http://")
	return fmt.Sprintf("%s/%s:%s", schemaless, repo, tag)
}

func (t *Test) Stop() {
	t.cancel()
	_ = t.ln.Close()
}
