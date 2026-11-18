// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

import (
	"encoding/json"
	"reflect"
)

func MarshalJSON(v any) ([]byte, error) {
	SetFields(v)
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return data, nil
}

func SetFields(v any) {
	rv := reflect.ValueOf(v)
	visit(rv)
}

func visit(rv reflect.Value) {
	switch v := rv.Interface().(type) {
	case Blockdev:
		v.SetDriver(v.DriverName())
	case Device:
		v.SetDriver(v.DriverName())
	case Netdev:
		v.SetType(v.TypeName())
	}

	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return
		}
		visit(rv.Elem())
	case reflect.Slice:
		for rv := range rv.Seq() {
			visit(rv.Addr())
		}
	case reflect.Struct:
		for _, fld := range rv.Fields() {
			if fld.CanAddr() {
				visit(fld.Addr())
			} else {
				visit(fld)
			}
		}
	default:
	}
}
