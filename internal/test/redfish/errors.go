// SPDX-FileCopyrightText: SAP SE or an SAP affiliate company and IronCore contributors
// SPDX-License-Identifier: Apache-2.0

package redfish

import (
	"fmt"
	"net/http"

	"github.com/ironcore-dev/metal-operator/internal/test/redfish/api"
)

type APIErrorEnvelope interface {
	ErrorEnvelope() api.ErrorEnvelope
	StatusCode() int
}

type Error struct {
	Envelope api.ErrorEnvelope
	Code     int
}

func (e *Error) Error() string {
	return e.Envelope.Error.Message
}

func (e *Error) StatusCode() int {
	return e.Code
}

func (e *Error) ErrorEnvelope() api.ErrorEnvelope {
	return e.Envelope
}

const (
	SeverityWarning  = "Warning"
	SeverityCritical = "Critical"
)

func newError(statusCode int, code, message, severity string) *Error {
	return &Error{
		Envelope: api.ErrorEnvelope{
			Error: api.Status{
				Code:    code,
				Message: message,
				ExtendedInfo: []api.ExtendedInfo{{
					MessageID: code,
					Message:   message,
					Severity:  severity,
				}},
			},
		},
		Code: statusCode,
	}
}

func NewResourceNotFoundError(typ, id string) *Error {
	code := "Base.1.0.ResourceNotFound"
	message := fmt.Sprintf("%s %s not found", typ, id)
	return newError(http.StatusNotFound, code, message, SeverityWarning)
}

func NewInternalServerError(err error) *Error {
	code := "Base.1.0.InternalError"
	message := err.Error()
	return newError(http.StatusInternalServerError, code, message, SeverityCritical)
}

func NewMalformedJSONError(err error) *Error {
	code := "Base.1.0.MalformedJSON"
	message := err.Error()
	return newError(http.StatusBadRequest, code, message, SeverityWarning)
}
