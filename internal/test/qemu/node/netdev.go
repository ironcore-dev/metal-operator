// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

type Netdev interface {
	TypeName() string
	GetType() string
	SetType(typ string)
	GetID() string
	SetID(id string)
}

type NetdevBase struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

func (n *NetdevBase) cmdline()           {}
func (n *NetdevBase) GetType() string    { return n.Type }
func (n *NetdevBase) SetType(typ string) { n.Type = typ }
func (n *NetdevBase) GetID() string      { return n.ID }
func (n *NetdevBase) SetID(id string)    { n.ID = id }

type NetdevUser struct {
	NetdevBase
	DNS      string   `json:"dns,omitempty"`
	Hostfwd  []string `json:"hostfwd,omitempty"`
	TFTP     string   `json:"tftp,omitempty"`
	Bootfile string   `json:"bootfile,omitempty"`
}

const NetdevTypeUser = "user"

func (*NetdevUser) TypeName() string { return NetdevTypeUser }

type NetdevStream struct {
	NetdevBase
	Addr   SocketAddress `json:"addr"`
	Server bool          `json:"server,omitempty"`
}

type SocketAddress struct {
	Type               SocketAddressType `json:"type"`
	*InetSocketAddress `json:",omitempty"`
	*UnixSocketAddress `json:",omitempty"`
}

type InetSocketAddress struct {
	Host string `json:"host"`
	Port string `json:"port"`
}

type UnixSocketAddress struct {
	Path string `json:"path"`
}

type SocketAddressType string

const (
	SocketAddressTypeInet SocketAddressType = "inet"
	SocketAddressTypeUnix SocketAddressType = "unix"
)

const NetdevTypeStream = "stream"

func (*NetdevStream) TypeName() string { return NetdevTypeStream }
