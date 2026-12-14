// SPDX-FileCopyrightText: 2025 Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package bmc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/stmcginnis/gofish/schemas"
	ctrl "sigs.k8s.io/controller-runtime"
)

// SimpleUpdateRequestBody extends SimpleUpdateParameters with an OEM apply-time field.
type SimpleUpdateRequestBody struct {
	schemas.UpdateServiceSimpleUpdateParameters
	RedfishOperationApplyTime schemas.OperationApplyTime `json:"@Redfish.OperationApplyTime,omitempty"`
}

// upgradeRequestBodyFn builds a vendor-specific request body from update parameters.
type upgradeRequestBodyFn func(parameters *schemas.UpdateServiceSimpleUpdateParameters) *SimpleUpdateRequestBody

// upgradeTaskMonitorURIFn extracts the task monitor URI from the update response.
type upgradeTaskMonitorURIFn func(response *http.Response) (string, error)

// taskMonitorDetailsFn parses vendor-specific task monitor details.
type taskMonitorDetailsFn func(ctx context.Context, response *http.Response) (*schemas.Task, error)

type InvalidBMCSettingsError struct {
	SettingName  string
	SettingValue any
	Message      string
}

func (e *InvalidBMCSettingsError) Error() string {
	return fmt.Sprintf("invalid BMC setting %s=%v: %s", e.SettingName, e.SettingValue, e.Message)
}

// upgradeVersion is the common firmware upgrade flow shared by all vendors.
// Vendor-specific parts are injected via callbacks.
func upgradeVersion(ctx context.Context, base *RedfishBaseBMC, params *schemas.UpdateServiceSimpleUpdateParameters, requestBodyFn upgradeRequestBodyFn, taskMonitorURIFn upgradeTaskMonitorURIFn) (string, bool, error) {
	log := ctrl.LoggerFrom(ctx)
	service := base.client.GetService()

	updateService, err := service.UpdateService()
	if err != nil {
		return "", false, err
	}

	type tActions struct {
		SimpleUpdate struct {
			AllowableValues []string `json:"TransferProtocol@Redfish.AllowableValues"`
			Target          string
		} `json:"#UpdateService.SimpleUpdate"`
		StartUpdate schemas.ActionTarget `json:"#UpdateService.StartUpdate"`
	}

	var tUS struct {
		Actions tActions
	}

	if err = json.Unmarshal(updateService.RawData, &tUS); err != nil {
		return "", false, err
	}

	requestBody := requestBodyFn(params)

	updateService.DisableEtagMatch(true)

	resp, err := updateService.PostWithResponse(tUS.Actions.SimpleUpdate.Target, &requestBody)
	if err != nil {
		return "", false, err
	}
	defer func(Body io.ReadCloser) {
		if err := Body.Close(); err != nil {
			log.Error(err, "Failed to close response body")
		}
	}(resp.Body)

	// Any error past this point is fatal, as we cannot issue multiple upgrade requests.
	// Expectation is to move to failed state, and manually check the status before retrying.
	log.V(1).Info("Update has been issued", "ResponseCode", resp.StatusCode)
	if resp.StatusCode != http.StatusAccepted {
		rawBody, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", true,
				fmt.Errorf("failed to accept the upgrade request and read the response body: %w, statusCode: %v",
					err, resp.StatusCode)
		}
		return "", true,
			fmt.Errorf("failed to accept the upgrade request %v, statusCode %v",
				string(rawBody), resp.StatusCode)
	}

	taskMonitorURI, err := taskMonitorURIFn(resp)
	if err != nil {
		return "", true, fmt.Errorf("failed to read task monitor URI: %w", err)
	}

	log.V(1).Info("Update has been accepted", "Response", taskMonitorURI)
	return taskMonitorURI, false, nil
}

// getUpgradeTask is the common task polling flow shared by all vendors.
func getUpgradeTask(ctx context.Context, base *RedfishBaseBMC, taskURI string, parseTaskDetails taskMonitorDetailsFn) (*schemas.Task, error) {
	log := ctrl.LoggerFrom(ctx)

	respTask, err := base.client.GetService().GetClient().Get(taskURI)
	if err != nil {
		return nil, err
	}
	defer func(Body io.ReadCloser) {
		if err := Body.Close(); err != nil {
			log.Error(err, "Failed to close response body")
		}
	}(respTask.Body)

	if respTask.StatusCode != http.StatusAccepted && respTask.StatusCode != http.StatusOK {
		respTaskRawBody, err := io.ReadAll(respTask.Body)
		if err != nil {
			return nil,
				fmt.Errorf("failed to get the upgrade Task details and read the response body: %w, statusCode: %v",
					err, respTask.StatusCode)
		}
		return nil,
			fmt.Errorf("failed to get the upgrade Task details. %v, statusCode %v",
				string(respTaskRawBody), respTask.StatusCode)
	}

	return parseTaskDetails(ctx, respTask)
}

// httpBasedGetBMCSettingAttribute retrieves BMC settings via HTTP GET.
// Shared by HPE and Lenovo which use "<HTTP METHOD> <URI>" format attributes.
func httpBasedGetBMCSettingAttribute(c schemas.Client, attributes map[string]string) (schemas.SettingsAttributes, error) {
	if c == nil {
		return nil, fmt.Errorf("failed to get client from gofish service")
	}
	result := schemas.SettingsAttributes{}
	var errs []error
	for key, data := range attributes {
		parts := strings.Fields(key)
		if len(parts) != 2 {
			errs = append(errs, fmt.Errorf("invalid attribute format: %s\n expected '<HTTP METHOD> <URI>'", key))
			continue
		}
		if parts[0] == MultiStepMethod {
			setting, err := ParseMultiStepSetting(parts[1], []byte(data))
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid %s attribute %s: %w", MultiStepMethod, key, err))
				continue
			}
			currentBody, _, exists, err := getResourceTarget(c, setting.Verify.URI)
			if err != nil {
				errs = append(errs, fmt.Errorf("failed to GET %s verify target %s: %w", MultiStepMethod, setting.Verify.URI, err))
				continue
			}
			if exists && isSubMap(currentBody, setting.Verify.Expected) {
				result[key] = data
			} else {
				// Return a readable mismatch, not the configuration envelope.
				result[key] = ""
			}
			continue
		}
		resp, err := c.Get(parts[1])
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to GET attribute %s to URL %s: %w", key, parts[1], err))
			continue
		}
		respRawBody, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to read response body for url %s: %w", parts[1], err))
			continue
		}
		okCodes := []int{http.StatusOK, http.StatusNoContent}
		if !slices.Contains(okCodes, resp.StatusCode) {
			errs = append(errs, fmt.Errorf("failed to GET attribute %s: received status code %d", parts[1], resp.StatusCode))
			continue
		}
		var respData map[string]any
		err = json.Unmarshal(respRawBody, &respData)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to unmarshal response body for GET url %s: %w\nbody: %v", parts[1], err, string(respRawBody)))
			continue
		}
		var dataMap map[string]any
		err = json.Unmarshal([]byte(data), &dataMap)
		if err != nil {
			errs = append(errs, fmt.Errorf("failed to unmarshal spec data for url %s: %w\nbody: %v", parts[1], err, data))
			continue
		}
		if isSubMap(respData, dataMap) {
			result[key] = data
		} else {
			// All desired fields null: write-only semantics — return nil.
			allNull := len(dataMap) > 0
			for k := range dataMap {
				if v, ok := respData[k]; !ok || v != nil {
					allNull = false
					break
				}
			}
			if allNull {
				result[key] = nil
			} else {
				result[key] = string(respRawBody)
			}
		}
	}
	return result, errors.Join(errs...)
}

// httpBasedUpdateBMCAttributes applies BMC attributes via HTTP POST/PATCH, returning URI+ETag per key.
// Failed POSTs record the gofish error in ApplyResult.RedfishError for vendor-specific handling.
func httpBasedUpdateBMCAttributes(c schemas.Client, attrs schemas.SettingsAttributes, applyTime schemas.SettingsApplyTime) (map[string]ApplyResult, error) {
	if applyTime != schemas.ImmediateSettingsApplyTime {
		return nil, fmt.Errorf("does not support scheduled apply time for BMC attributes")
	}
	if c == nil {
		return nil, fmt.Errorf("failed to get client from gofish service")
	}
	okCodes := []int{http.StatusOK, http.StatusAccepted, http.StatusNoContent, http.StatusCreated}
	results := make(map[string]ApplyResult, len(attrs))
	var errs []error
	for attr, value := range attrs {
		parts := strings.Fields(attr)
		if len(parts) != 2 {
			errs = append(errs, fmt.Errorf("invalid attribute format: %s\n expected '<HTTP METHOD> <URI>'", attr))
			continue
		}
		url := parts[1]
		var jsonBytes []byte
		if vStr, ok := value.(string); ok {
			jsonBytes = []byte(vStr)
		} else {
			var err error
			jsonBytes, err = json.Marshal(value)
			if err != nil {
				errs = append(errs, fmt.Errorf("failed to marshal spec data for url %s: %w\nbody: %v", url, err, value))
				continue
			}
		}
		valueMap := map[string]any{}
		if err := json.Unmarshal(jsonBytes, &valueMap); err != nil {
			errs = append(errs, fmt.Errorf("failed to unmarshal spec data for url %s: %w\nbody: %v", url, err, value))
			continue
		}
		switch parts[0] {
		case MultiStepMethod:
			setting, err := ParseMultiStepSetting(url, jsonBytes)
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid %s attribute %s: %w", MultiStepMethod, attr, err))
				continue
			}
			result, err := applyMultiStepSetting(c, setting)
			if err != nil {
				errs = append(errs, fmt.Errorf("failed to apply %s attribute %s: %w", MultiStepMethod, attr, err))
				continue
			}
			results[attr] = result

		case http.MethodPost:
			resp, err := c.Post(url, valueMap)
			if err != nil {
				if gofishErr, ok := errors.AsType[*schemas.Error](err); ok {
					results[attr] = ApplyResult{
						URI:          url,
						IsPost:       true,
						RedfishError: gofishErr,
					}
				}
				errs = append(errs, fmt.Errorf("failed to POST attribute %s to URL %s: %w", attr, url, err))
				continue
			}
			_ = resp.Body.Close()
			if !slices.Contains(okCodes, resp.StatusCode) {
				errs = append(errs, fmt.Errorf("failed to POST attribute %s: received status code %d", attr, resp.StatusCode))
				continue
			}
			resourceURI := resp.Header.Get("Location")
			if resourceURI == "" {
				resourceURI = url
			}
			appliedETag := resp.Header.Get("ETag")

			// Lenovo XCC POST returns Location but no ETag - GET to retrieve it
			// (similar to HPE PATCH behavior in lines 286-297)
			if appliedETag == "" && resourceURI != url {
				if getResp, err := c.Get(resourceURI); err == nil {
					_, _ = io.Copy(io.Discard, getResp.Body)
					_ = getResp.Body.Close()
					if getETag := getResp.Header.Get("ETag"); getETag != "" {
						appliedETag = getETag
					}
				}
			}

			results[attr] = ApplyResult{
				URI:    resourceURI,
				ETag:   appliedETag,
				IsPost: true,
			}

		case http.MethodPatch:
			var ifMatchHeader map[string]string
			getResp, getErr := c.Get(url)
			if getErr != nil {
				errs = append(errs, fmt.Errorf("failed to GET ETag for PATCH %s: %w", url, getErr))
				continue
			}
			_, _ = io.Copy(io.Discard, getResp.Body)
			_ = getResp.Body.Close()
			if getResp.StatusCode < http.StatusOK || getResp.StatusCode >= http.StatusMultipleChoices {
				errs = append(errs, fmt.Errorf("failed to GET ETag for PATCH %s: status %d", url, getResp.StatusCode))
				continue
			}
			if etag := getResp.Header.Get("ETag"); etag != "" {
				ifMatchHeader = map[string]string{"If-Match": etag}
			}
			resp, err := c.PatchWithHeaders(url, valueMap, ifMatchHeader)
			if err != nil {
				errs = append(errs, fmt.Errorf("failed to PATCH attribute %s to URL %s: %w", attr, url, err))
				continue
			}
			_ = resp.Body.Close()
			if !slices.Contains(okCodes, resp.StatusCode) {
				errs = append(errs, fmt.Errorf("failed to PATCH attribute %s: received status code %d", attr, resp.StatusCode))
				continue
			}
			appliedETag := resp.Header.Get("ETag")
			// HPE iLO (and possibly other BMCs) issue a "transaction" ETag in the PATCH
			// response that does not match the resource's stable GET ETag. Storing the
			// PATCH-response ETag causes FetchETags to detect a mismatch on every
			// reconcile, re-applying identical settings indefinitely. Confirmed on
			// iLO 6 v1.76 and iLO 7 (Gen12).
			if getResp, err := c.Get(url); err == nil {
				_, _ = io.Copy(io.Discard, getResp.Body)
				_ = getResp.Body.Close()
				if getETag := getResp.Header.Get("ETag"); getETag != "" {
					appliedETag = getETag
				}
			}
			results[attr] = ApplyResult{URI: url, ETag: appliedETag}

		default:
			errs = append(errs, fmt.Errorf("unsupported HTTP method %s for attribute %s", parts[0], attr))
		}
	}
	return results, errors.Join(errs...)
}

// MultiStepMethod is the settings key prefix for MULTISTEP definitions: "MULTISTEP <name>".
const MultiStepMethod = "MULTISTEP"

// Supported MULTISTEP step conditions.
const (
	MultiStepWhenNotFound  = "NotFound"
	MultiStepWhenDifferent = "Different"
)

var multiStepNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)

// MultiStepSetting describes how a readable resource is verified, created, and updated
// using standard Redfish requests. Only the fixed workflow GET → POST (NotFound) or
// PATCH (Different) → GET is supported.
type MultiStepSetting struct {
	Verify MultiStepVerify `json:"verify"`
	Steps  []MultiStepStep `json:"steps"`
}

// MultiStepVerify reads the target resource and compares it with the expected fields.
type MultiStepVerify struct {
	Method   string         `json:"method"`
	URI      string         `json:"uri"`
	Expected map[string]any `json:"expected"`
}

// MultiStepStep is a write request executed when its condition matches.
type MultiStepStep struct {
	When   string         `json:"when"`
	Method string         `json:"method"`
	URI    string         `json:"uri"`
	Body   map[string]any `json:"body"`
}

// ParseMultiStepSetting validates a MULTISTEP definition before any BMC request.
func ParseMultiStepSetting(name string, data []byte) (MultiStepSetting, error) {
	var setting MultiStepSetting
	if !multiStepNamePattern.MatchString(name) {
		return setting, fmt.Errorf("%s name %q must be 1-63 characters of letters, digits, '.', '_' or '-'", MultiStepMethod, name)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&setting); err != nil {
		return setting, fmt.Errorf("invalid %s JSON: %w", MultiStepMethod, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return setting, fmt.Errorf("%s value must contain exactly one JSON object", MultiStepMethod)
	}
	if setting.Verify.Method != http.MethodGet {
		return setting, fmt.Errorf("verify.method must be %s", http.MethodGet)
	}
	if !isResourcePath(setting.Verify.URI) {
		return setting, fmt.Errorf("verify.uri must be an absolute resource path without host, query, or fragment")
	}
	if len(setting.Verify.Expected) == 0 {
		return setting, fmt.Errorf("verify.expected must be a non-empty object")
	}
	if len(setting.Steps) != 2 {
		return setting, fmt.Errorf("steps must contain exactly one %s POST and one %s PATCH step",
			MultiStepWhenNotFound, MultiStepWhenDifferent)
	}
	seen := map[string]bool{}
	for i, step := range setting.Steps {
		switch {
		case step.When == MultiStepWhenNotFound && step.Method == http.MethodPost:
		case step.When == MultiStepWhenDifferent && step.Method == http.MethodPatch:
			if step.URI != setting.Verify.URI {
				return setting, fmt.Errorf("steps[%d]: %s PATCH uri must equal verify.uri", i, MultiStepWhenDifferent)
			}
		default:
			return setting, fmt.Errorf("steps[%d]: unsupported combination when=%q method=%q; supported are %s/POST and %s/PATCH",
				i, step.When, step.Method, MultiStepWhenNotFound, MultiStepWhenDifferent)
		}
		if seen[step.When] {
			return setting, fmt.Errorf("steps[%d]: duplicate condition %q", i, step.When)
		}
		seen[step.When] = true
		if !isResourcePath(step.URI) {
			return setting, fmt.Errorf("steps[%d]: uri must be an absolute resource path without host, query, or fragment", i)
		}
		if len(step.Body) == 0 {
			return setting, fmt.Errorf("steps[%d]: body must be a non-empty object", i)
		}
	}
	return setting, nil
}

func (s MultiStepSetting) step(when string) MultiStepStep {
	for _, step := range s.Steps {
		if step.When == when {
			return step
		}
	}
	return MultiStepStep{}
}

func isResourcePath(uri string) bool {
	parsed, err := neturl.ParseRequestURI(uri)
	return err == nil && strings.HasPrefix(uri, "/") && !strings.HasPrefix(uri, "//") &&
		!strings.ContainsAny(uri, "?#") && !parsed.IsAbs() && parsed.Host == "" && parsed.Path != "/"
}

func applyMultiStepSetting(c schemas.Client, setting MultiStepSetting) (ApplyResult, error) {
	targetURI := setting.Verify.URI
	current, etag, exists, err := getResourceTarget(c, targetURI)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("failed to read verify target: %w", err)
	}
	if exists && isSubMap(current, setting.Verify.Expected) {
		return ApplyResult{URI: targetURI, ETag: etag, IsMultiStep: true}, nil
	}

	var response *http.Response
	if exists {
		patch := setting.step(MultiStepWhenDifferent)
		var headers map[string]string
		if etag != "" {
			headers = map[string]string{"If-Match": etag}
		}
		response, err = c.PatchWithHeaders(patch.URI, patch.Body, headers)
	} else {
		post := setting.step(MultiStepWhenNotFound)
		response, err = c.Post(post.URI, post.Body)
	}
	if err != nil {
		return ApplyResult{}, fmt.Errorf("BMC write failed: %w", err)
	}
	if err := checkSynchronousWriteResponse(response); err != nil {
		return ApplyResult{}, err
	}

	current, etag, exists, err = getResourceTarget(c, targetURI)
	if err != nil {
		return ApplyResult{}, fmt.Errorf("failed to verify target: %w", err)
	}
	if !exists || !isSubMap(current, setting.Verify.Expected) {
		return ApplyResult{}, fmt.Errorf("verify target does not match verify.expected after write")
	}
	return ApplyResult{URI: targetURI, ETag: etag, IsMultiStep: true}, nil
}

// checkSynchronousWriteResponse accepts only synchronous success codes without a Redfish error payload.
func checkSynchronousWriteResponse(response *http.Response) error {
	raw, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		return fmt.Errorf("failed to read write response: %w", readErr)
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated &&
		response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("unsupported %s write response status %d; synchronous completion is required", MultiStepMethod, response.StatusCode)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return fmt.Errorf("failed to decode write response: %w", err)
	}
	if len(body.Error) > 0 && string(body.Error) != "null" {
		return fmt.Errorf("BMC returned an error payload with HTTP status %d", response.StatusCode)
	}
	return nil
}

func getResourceTarget(c schemas.Client, targetURI string) (map[string]any, string, bool, error) {
	resp, err := c.Get(targetURI)
	if err != nil {
		if isRedfishNotFound(err) {
			return nil, "", false, nil
		}
		return nil, "", false, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return nil, "", false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, "", false, fmt.Errorf("received status code %d", resp.StatusCode)
	}
	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", false, fmt.Errorf("failed to read response body: %w", err)
	}
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil {
		return nil, "", false, fmt.Errorf("failed to unmarshal response body: %w", err)
	}
	return body, resp.Header.Get("ETag"), true, nil
}

func isRedfishNotFound(err error) bool {
	var redfishErr *schemas.Error
	return errors.As(err, &redfishErr) && redfishErr.HTTPReturnedStatusCode == http.StatusNotFound
}

// isSubMap checks if sub is a subset of main (recursively for nested maps).
func isSubMap(main, sub map[string]any) bool {
	for k, vSub := range sub {
		vMain, ok := main[k]
		if !ok {
			return false
		}
		switch vSubTyped := vSub.(type) {
		case map[string]any:
			vMainTyped, ok := vMain.(map[string]any)
			if !ok || !isSubMap(vMainTyped, vSubTyped) {
				return false
			}
		case []any:
			// For arrays, check that every desired element is present as a prefix
			// of the actual array. Some BMCs (e.g. Lenovo XCC) pad fixed-length
			// arrays with empty strings on GET but reject empty strings on PATCH,
			// so an exact match is not achievable. We consider the desired slice
			// satisfied if the actual slice contains all desired elements at the
			// same indices and any extra elements in the actual slice are empty strings.
			vMainSlice, ok := vMain.([]any)
			if !ok || len(vMainSlice) < len(vSubTyped) {
				return false
			}
			for i, elem := range vSubTyped {
				if !reflect.DeepEqual(vMainSlice[i], elem) {
					return false
				}
			}
			for _, extra := range vMainSlice[len(vSubTyped):] {
				if extra != "" {
					return false
				}
			}
		default:
			if !reflect.DeepEqual(vMain, vSub) {
				return false
			}
		}
	}
	return true
}

// checkAttributes validates attributes against a filtered registry, returning
// whether a reset is required and any validation errors.
func checkAttributes(
	attrs schemas.SettingsAttributes,
	filtered map[string]schemas.Attributes,
) (reset bool, err error) {
	reset = false
	var errs []error
	// TODO: add support for Map/Object attribute types
	for name, value := range attrs {
		entryAttribute, ok := filtered[name]
		if !ok {
			err := &InvalidBMCSettingsError{
				SettingName:  name,
				SettingValue: value,
				Message:      "attribute not found or is immutable/hidden",
			}
			errs = append(errs, err)
			continue
		}
		if entryAttribute.ResetRequired {
			reset = true
		}
		// Password attrs: value is opaque and cannot be validated against registry bounds — skip.
		if entryAttribute.Type == schemas.PasswordAttributeType {
			continue
		}
		switch entryAttribute.Type {
		case schemas.IntegerAttributeType:
			if _, ok := value.(int); !ok {
				err := &InvalidBMCSettingsError{
					SettingName:  name,
					SettingValue: value,
					Message: fmt.Sprintf("attribute value has wrong type. needed '%s'",
						entryAttribute.Type,
					),
				}
				errs = append(errs, err)
			}
		case schemas.StringAttributeType:
			if _, ok := value.(string); !ok {
				err := &InvalidBMCSettingsError{
					SettingName:  name,
					SettingValue: value,
					Message: fmt.Sprintf("attribute value has wrong type. needed '%s'",
						entryAttribute.Type,
					),
				}
				errs = append(errs, err)
			}
		case schemas.EnumerationAttributeType:
			if _, ok := value.(string); !ok {
				err := &InvalidBMCSettingsError{
					SettingName:  name,
					SettingValue: value,
					Message: fmt.Sprintf("attribute value has wrong type. needed '%s'",
						entryAttribute.Type,
					),
				}
				errs = append(errs, err)
				break
			}
			var validEnum bool
			for _, attrValue := range entryAttribute.Value {
				if attrValue.ValueName == value.(string) {
					validEnum = true
					break
				}
				// Accept ValueDisplayName as input and substitute the canonical ValueName.
				if attrValue.ValueDisplayName == value.(string) {
					attrs[name] = attrValue.ValueName
					validEnum = true
					break
				}
			}
			if !validEnum {
				err := &InvalidBMCSettingsError{
					SettingName:  name,
					SettingValue: value,
					Message:      fmt.Sprintf("attributes value is unknown. Valid Attributes %v", entryAttribute.Value),
				}
				errs = append(errs, err)
			}
		case schemas.BooleanAttributeType:
			if _, ok := value.(bool); !ok {
				err := &InvalidBMCSettingsError{
					SettingName:  name,
					SettingValue: value,
					Message: fmt.Sprintf("attribute value has wrong type. needed '%s'",
						entryAttribute.Type,
					),
				}
				errs = append(errs, err)
			}
		default:
			err := &InvalidBMCSettingsError{
				SettingName:  name,
				SettingValue: value,
				Message: fmt.Sprintf("attribute value has wrong type. needed '%s'",
					entryAttribute.Type,
				),
			}
			errs = append(errs, err)
		}
	}
	return reset, errors.Join(errs...)
}

// pendingCheckFn checks if a single firmware inventory item is pending/staged.
type pendingCheckFn func(*schemas.SoftwareInventory) bool

// getComponentFiltersFn returns vendor-specific component filters for a component type.
type getComponentFiltersFn func(ComponentType) []string

// matchComponentFilterFn checks if a component matches any filter.
type matchComponentFilterFn func(*schemas.SoftwareInventory, []string) bool

// checkPendingComponentUpgrade is the shared logic for checking pending component upgrades.
// Vendor-specific behavior is injected via callbacks.
func checkPendingComponentUpgrade(ctx context.Context, base *RedfishBaseBMC, componentType ComponentType, getFilters getComponentFiltersFn, matchFilter matchComponentFilterFn, checkPending pendingCheckFn,
) (bool, error) {
	log := ctrl.LoggerFrom(ctx)

	service := base.client.GetService()
	updateService, err := service.UpdateService()
	if err != nil {
		return false, fmt.Errorf("failed to get UpdateService: %w", err)
	}

	firmwareInventory, err := updateService.FirmwareInventory()
	if err != nil {
		return false, fmt.Errorf("failed to get FirmwareInventory: %w", err)
	}

	filters := getFilters(componentType)
	for _, fw := range firmwareInventory {
		if !matchFilter(fw, filters) {
			continue
		}
		if checkPending(fw) {
			log.V(1).Info("Found pending component upgrade",
				"id", fw.ID,
				"version", fw.Version)
			return true, nil
		}
	}

	return false, nil
}

// httpFetchETags issues a GET for each URI and returns URI → ETag. Shared by HPE and Lenovo.
func httpFetchETags(c schemas.Client, uris []string) (map[string]string, error) {
	if c == nil {
		return nil, fmt.Errorf("failed to get client for FetchETags")
	}
	result := make(map[string]string, len(uris))
	var errs []error
	for _, uri := range uris {
		resp, err := c.Get(uri)
		if err != nil {
			// 404: POST-created resource gone — treat as empty, not an error.
			var redfishErr *schemas.Error
			if errors.As(err, &redfishErr) && redfishErr.HTTPReturnedStatusCode == http.StatusNotFound {
				result[uri] = ""
				continue
			}
			errs = append(errs, fmt.Errorf("FetchETags GET %s: %w", uri, err))
			continue
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
			errs = append(errs, fmt.Errorf("FetchETags GET %s: unexpected status %d", uri, resp.StatusCode))
			continue
		}
		result[uri] = resp.Header.Get("ETag")
	}
	return result, errors.Join(errs...)
}
