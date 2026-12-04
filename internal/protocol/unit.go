package protocol

import "errors"

// UnitCanaryRef is the sole experimental control ref; ordinary Dispatch stays main-only.
const UnitCanaryRef = "experiment/ci-unit-l9-1203"

// ValidateUnitDispatch reuses the ten canonical inputs. The synthetic source registration is
// independently required at acquisition; this validation never grants production admission.
func ValidateUnitDispatch(request Dispatch) error {
	if request.Inputs["mode"] != "full" || request.Inputs["purpose"] != "admission" ||
		request.Inputs["platforms"] != "all" || request.Inputs["selector"] != "all" {
		return errors.New("invalid unit dispatch")
	}
	if request.Ref == "main" && request.Inputs["concern"] == "core" {
		return request.Validate()
	}
	if request.Ref != UnitCanaryRef || request.Inputs["concern"] != "canary" {
		return errors.New("invalid unit dispatch")
	}
	canonical := request
	canonical.Ref = "main"
	return canonical.Validate()
}
