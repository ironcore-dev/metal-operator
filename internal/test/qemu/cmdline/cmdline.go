// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package cmdline

import (
	"encoding/json"
	"fmt"

	"github.com/ironcore-dev/metal-operator/internal/test/qemu/node"
)

func MarshalDevice(device node.Device) (string, error) {
	node.SetFields(device)
	data, err := json.Marshal(device)
	if err != nil {
		return "", fmt.Errorf("marshalling device %T: %w", device, err)
	}
	return string(data), nil
}

func MarshalBlockdev(blockdev node.Blockdev) (string, error) {
	node.SetFields(blockdev)
	data, err := json.Marshal(blockdev)
	if err != nil {
		return "", fmt.Errorf("marshalling blockdev %T: %w", blockdev, err)
	}
	return string(data), nil
}

func MarshalNetdev(netdev node.Netdev) (string, error) {
	node.SetFields(netdev)
	data, err := json.Marshal(netdev)
	if err != nil {
		return "", fmt.Errorf("marshalling netdev %T: %w", netdev, err)
	}
	return string(data), nil
}

func Encode(n node.Cmdline) ([]string, error) {
	switch n := n.(type) {
	case node.Device:
		devStr, err := MarshalDevice(n)
		if err != nil {
			return nil, err
		}

		return []string{"-device", devStr}, nil
	case node.Blockdev:
		devStr, err := MarshalBlockdev(n)
		if err != nil {
			return nil, err
		}

		return []string{"-blockdev", devStr}, nil
	case node.Netdev:
		devStr, err := MarshalNetdev(n)
		if err != nil {
			return nil, err
		}

		return []string{"-netdev", devStr}, nil
	case *node.PFlash:
		var readonly string
		if n.ReadOnly {
			readonly = ",readonly=on"
		}
		return []string{"-drive", "if=pflash,format=" + n.Format + readonly + ",file=" + n.File}, nil
	default:
		return nil, fmt.Errorf("unknown node type %T", n)
	}
}
