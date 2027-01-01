package profile

import "testing"

func TestValidate(t *testing.T) {
	for _, raw := range []string{`{}`, `{"filesystem":{"read":["/workspace"],"allow":["/work"]}}`, `{"network":{"block":true}}`} {
		if err := Validate(raw); err != nil {
			t.Errorf("rejected %s: %v", raw, err)
		}
	}
	for _, raw := range []string{`null`, `[]`, `{}` + "{}", `{`, `{"typo":true}`, `{"filesystem":{"allow":"/work"}}`, `{"network":{"block":"yes"}}`} {
		if err := Validate(raw); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
