// Package v1alpha1 defines the operator's Kubernetes API.
package v1alpha1

import (
	"slices"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

var GroupVersion = schema.GroupVersion{Group: "nono.sh", Version: "v1alpha1"}

func AddToScheme(s *runtime.Scheme) error {
	s.AddKnownTypes(GroupVersion, &NonoRun{}, &NonoRunList{}, &NonoPolicy{}, &NonoPolicyList{})
	metav1.AddToGroupVersion(s, GroupVersion)
	return nil
}

type NonoRun struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              RunSpec   `json:"spec"`
	Status            RunStatus `json:"status,omitempty"`
}

type RunSpec struct {
	PolicyRef string     `json:"policyRef"`
	Command   []string   `json:"command"`
	Workspace *Workspace `json:"workspace,omitempty"`
}

type Workspace struct {
	PersistentVolumeClaim string `json:"persistentVolumeClaim"`
}

type RunStatus struct {
	Phase          string             `json:"phase,omitempty"`
	JobName        string             `json:"jobName,omitempty"`
	JobUID         types.UID          `json:"jobUID,omitempty"`
	PolicyRevision string             `json:"policyRevision,omitempty"`
	Conditions     []metav1.Condition `json:"conditions,omitempty"`
}

type NonoRunList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []NonoRun `json:"items"`
}

type NonoPolicy struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              PolicySpec `json:"spec"`
}

type PolicySpec struct {
	Image                  string          `json:"image"`
	Profile                string          `json:"profile"`
	AllowedWorkspaceClaims []string        `json:"allowedWorkspaceClaims,omitempty"`
	Limits                 *AgentLimits    `json:"limits,omitempty"`
	HTTPS                  []HTTPSHost     `json:"https,omitempty"`
	Tools                  []ToolPolicy    `json:"tools,omitempty"`
	Audit                  bool            `json:"audit,omitempty"`
	Trust                  *WorkspaceTrust `json:"trust,omitempty"`
}

type WorkspaceTrust struct {
	Policy    string `json:"policy"`
	Bundle    string `json:"bundle"`
	PublicKey string `json:"publicKey"`
}

type HTTPSHost struct {
	Host       string           `json:"host"`
	Allow      []HTTPEndpoint   `json:"allow"`
	Credential *ProxyCredential `json:"credential,omitempty"`
}

type ProxyCredential struct {
	Name      string       `json:"name"`
	SecretRef SecretKeyRef `json:"secretRef"`
	Tool      string       `json:"tool,omitempty"`
}

type SecretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

type ToolPolicy struct {
	Name       string   `json:"name"`
	Executable string   `json:"executable"`
	Read       []string `json:"read,omitempty"`
	Write      []string `json:"write,omitempty"`
}

type HTTPEndpoint struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

type AgentLimits struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

type NonoPolicyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []NonoPolicy `json:"items"`
}

func (a *NonoRun) DeepCopyObject() runtime.Object {
	out := *a
	a.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	out.Spec.Command = slices.Clone(a.Spec.Command)
	if a.Spec.Workspace != nil {
		workspace := *a.Spec.Workspace
		out.Spec.Workspace = &workspace
	}
	out.Status.Conditions = slices.Clone(a.Status.Conditions)
	return &out
}

func (a *NonoRunList) DeepCopyObject() runtime.Object {
	out := *a
	a.ListMeta.DeepCopyInto(&out.ListMeta)
	out.Items = make([]NonoRun, len(a.Items))
	for i := range a.Items {
		out.Items[i] = *a.Items[i].DeepCopyObject().(*NonoRun)
	}
	return &out
}

func (p *NonoPolicy) DeepCopyObject() runtime.Object {
	out := *p
	p.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	out.Spec.AllowedWorkspaceClaims = slices.Clone(p.Spec.AllowedWorkspaceClaims)
	out.Spec.HTTPS = slices.Clone(p.Spec.HTTPS)
	for i := range out.Spec.HTTPS {
		out.Spec.HTTPS[i].Allow = slices.Clone(p.Spec.HTTPS[i].Allow)
		if credential := p.Spec.HTTPS[i].Credential; credential != nil {
			copy := *credential
			out.Spec.HTTPS[i].Credential = &copy
		}
	}
	out.Spec.Tools = slices.Clone(p.Spec.Tools)
	for i := range out.Spec.Tools {
		out.Spec.Tools[i].Read = slices.Clone(p.Spec.Tools[i].Read)
		out.Spec.Tools[i].Write = slices.Clone(p.Spec.Tools[i].Write)
	}
	if p.Spec.Limits != nil {
		limits := *p.Spec.Limits
		out.Spec.Limits = &limits
	}
	if p.Spec.Trust != nil {
		trust := *p.Spec.Trust
		out.Spec.Trust = &trust
	}
	return &out
}

func (p *NonoPolicyList) DeepCopyObject() runtime.Object {
	out := *p
	p.ListMeta.DeepCopyInto(&out.ListMeta)
	out.Items = make([]NonoPolicy, len(p.Items))
	for i := range p.Items {
		out.Items[i] = *p.Items[i].DeepCopyObject().(*NonoPolicy)
	}
	return &out
}
