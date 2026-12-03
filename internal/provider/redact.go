package provider

import "strings"

// redactedValue is put in place of a secret removed from an error message.
const redactedValue = "(sensitive value)"

// redactError returns the message of an error with every occurrence of the provided secrets replaced with a placeholder.
//
// Terraform prints diagnostics verbatim, also for attributes marked as sensitive, and the API client puts
// the request URL into transport errors and the response body into decoding errors.
// A secret used as a URL path segment, or returned by the API, would therefore end up in the Terraform output.
func redactError(err error, secrets ...string) string {
	errMessage := err.Error()

	for _, secret := range secrets {
		if secret != "" {
			errMessage = strings.ReplaceAll(errMessage, secret, redactedValue)
		}
	}

	return errMessage
}
