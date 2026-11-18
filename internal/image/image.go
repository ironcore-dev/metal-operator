// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package image

func JoinCmdline(cmdline, args string) string {
	if args == "" {
		return cmdline
	}
	return cmdline + " " + args
}
