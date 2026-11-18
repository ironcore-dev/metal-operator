// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package node

type Blockdev interface {
	DriverName() string
	GetDriver() string
	SetDriver(driver string)
	GetNodeName() string
	SetNodeName(nodeName string)
}

type BlockdevBase struct {
	Driver       string           `json:"driver"`
	NodeName     string           `json:"node-name,omitempty"`
	ReadOnly     bool             `json:"read-only,omitempty"`
	AutoReadOnly bool             `json:"auto-read-only,omitempty"`
	Discard      *BlockdevDiscard `json:"discard,omitempty"`
}

type BlockdevDiscard string

const (
	BlockdevIgnore BlockdevDiscard = "ignore"
	BlockdevUnmap  BlockdevDiscard = "unmap"
)

func (d *BlockdevBase) cmdline()                    {}
func (d *BlockdevBase) GetDriver() string           { return d.Driver }
func (d *BlockdevBase) SetDriver(driver string)     { d.Driver = driver }
func (d *BlockdevBase) GetNodeName() string         { return d.NodeName }
func (d *BlockdevBase) SetNodeName(nodeName string) { d.NodeName = nodeName }

type BlockdevGeneric struct {
	File Blockdev `json:"file"`
}

type BlockdevRaw struct {
	BlockdevBase
	BlockdevGeneric
}

const DriverRaw = "raw"

func (*BlockdevRaw) DriverName() string { return DriverRaw }

type BlockdevFile struct {
	BlockdevBase
	Filename string `json:"filename"`
}

const DriverFile = "file"

func (*BlockdevFile) DriverName() string { return DriverFile }

type BlockdevCurlBase struct {
	URL string `json:"url"`
}

type BlockdevCurlHTTP struct {
	BlockdevBase
	BlockdevCurlBase
}

const DriverHTTP = "http"

func (*BlockdevCurlHTTP) DriverName() string { return DriverHTTP }

type BlockdevQCOW2 struct {
	BlockdevBase
	BlockdevGeneric
	Backing Blockdev `json:"backing,omitempty"`
}

const DriverQCOW2 = "qcow2"

func (*BlockdevQCOW2) DriverName() string { return DriverQCOW2 }
