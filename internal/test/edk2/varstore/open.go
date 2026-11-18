// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package varstore

func Open(path string) (*Edk2VarStore, error) {
	qcow2, err := ProbeQcow2File(path)
	if err == nil && qcow2 {
		return ParseQcow2File(path)
	}
	return ParseFile(path)
}
