// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

import (
	"reflect"
	"testing"
)

func TestSetFields(t *testing.T) {
	for _, tc := range []struct {
		name     string
		v        any
		expected any
	}{
		{
			name: "blockdev",
			v: &BlockdevRaw{
				File: &BlockdevFile{
					Filename: "/my/file",
				},
			},
			expected: &BlockdevRaw{
				Driver: DriverRaw,
				File: &BlockdevFile{
					Driver:   DriverFile,
					Filename: "/my/file",
				},
			},
		},
		{
			name: "netdev",
			v:    &NetdevUser{},
			expected: &NetdevUser{
				Type: NetdevTypeUser,
			},
		},
		{
			name: "device",
			v:    &VirtIORNG{},
			expected: &VirtIORNG{
				Driver: DriverVirtIORNG,
			},
		},
		{
			name: "nested blockdev",
			v: &BlockdevQCOW2{
				Backing: &BlockdevRaw{
					File: &BlockdevCurlHTTP{
						URL: "http://127.0.0.1/myfile",
					},
				},
			},
			expected: &BlockdevQCOW2{
				Driver: DriverQCOW2,
				Backing: &BlockdevRaw{
					Driver: DriverRaw,
					File: &BlockdevCurlHTTP{
						Driver: DriverHTTP,
						URL:    "http://127.0.0.1/myfile",
					},
				},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetFields(tc.v)
			if !reflect.DeepEqual(tc.v, tc.expected) {
				t.Errorf("expected\n\t%#+v\ngot\n\t%#+v", tc.expected, tc.v)
			}
		})
	}
}
