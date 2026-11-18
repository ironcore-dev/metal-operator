// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package hostalias

import (
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

var schemaPrefixRegexp = regexp.MustCompile(`^[a-z]+://`)

type HostAliaser struct {
	hostnameAliaser func() hostnameAliaser
}

type hostnameAliaser interface {
	AliasHostname(s string) string
}

type mapHostAliaser map[string]string

func (a mapHostAliaser) AliasHostname(s string) string {
	if newName, ok := a[s]; ok {
		return newName
	}
	return s
}

type setHostAliaser struct {
	oldNames map[string]struct{}
	newName  string
}

func (a *setHostAliaser) AliasHostname(s string) string {
	if _, ok := a.oldNames[s]; ok {
		return a.newName
	}
	return s
}

func NewHostAliaser(oldnew ...string) *HostAliaser {
	if len(oldnew)%2 == 1 {
		panic("HostAliaser: odd argument count")
	}
	return &HostAliaser{
		hostnameAliaser: sync.OnceValue(func() hostnameAliaser {
			res := make(mapHostAliaser)
			for i := 0; i < len(oldnew); i += 2 {
				res[oldnew[i]] = oldnew[i+1]
			}
			return res
		}),
	}
}

var localhostNames = map[string]struct{}{
	"127.0.0.1": {},
	"localhost": {},
	"::1":       {},
	"0.0.0.0":   {},
	"::":        {},
}

func NewLocalhostAliaser(new string) *HostAliaser {
	return &HostAliaser{
		hostnameAliaser: sync.OnceValue(func() hostnameAliaser {
			return &setHostAliaser{
				oldNames: localhostNames,
				newName:  new,
			}
		}),
	}
}

func (h *HostAliaser) Alias(s string) (string, error) {
	hasSchema := schemaPrefixRegexp.MatchString(s)
	if !hasSchema {
		s = "schemaless://" + s
	}

	u, err := url.ParseRequestURI(s)
	if err != nil {
		return "", err
	}

	aliased := h.hostnameAliaser().AliasHostname(u.Hostname())

	if u.Port() != "" {
		u.Host = net.JoinHostPort(aliased, u.Port())
	} else {
		u.Host = aliased
	}

	res := u.String()
	if !hasSchema {
		res = strings.TrimPrefix(res, "schemaless://")
	}

	return res, nil
}

func AliasHost(s string, oldName, alias string) (string, error) {
	return NewHostAliaser(oldName, alias).Alias(s)
}

func AliasLocalhost(s string, alias string) (string, error) {
	return NewLocalhostAliaser(alias).Alias(s)
}

func MustAliasLocalhost(s string, alias string) string {
	aliased, err := AliasLocalhost(s, alias)
	if err != nil {
		panic(err)
	}
	return aliased
}
