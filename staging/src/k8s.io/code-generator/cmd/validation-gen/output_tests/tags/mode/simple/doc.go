/*
Copyright 2025 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// +k8s:validation-gen=TypeMeta
// +k8s:validation-gen-scheme-registry=k8s.io/code-generator/cmd/validation-gen/testscheme.Scheme

// This is a test package for mode-based validation.
package simple

import "k8s.io/code-generator/cmd/validation-gen/testscheme"

var localSchemeBuilder = testscheme.New()

// ServiceType represents the type of service.
type ServiceType string

const (
	ServiceTypeClusterIP    ServiceType = "ClusterIP"
	ServiceTypeNodePort     ServiceType = "NodePort"
	ServiceTypeLoadBalancer ServiceType = "LoadBalancer"
	ServiceTypeExternalName ServiceType = "ExternalName"
)

// ServiceSpec demonstrates mode-based validation similar to Kubernetes Service.
type ServiceSpec struct {
	TypeMeta int

	// +k8s:mode
	Type ServiceType `json:"type"`

	// ClusterIPs is optional for ClusterIP, NodePort, LoadBalancer modes,
	// but forbidden for ExternalName mode.
	// +k8s:member("ClusterIP")=+k8s:optional
	// +k8s:member("NodePort")=+k8s:optional
	// +k8s:member("LoadBalancer")=+k8s:optional
	// +k8s:member("ExternalName")=+k8s:forbidden
	ClusterIPs []string `json:"clusterIPs,omitempty"`

	// ExternalName is required for ExternalName mode,
	// but forbidden for all other modes.
	// +k8s:member("ExternalName")=+k8s:required
	// +k8s:member("ClusterIP")=+k8s:forbidden
	// +k8s:member("NodePort")=+k8s:forbidden
	// +k8s:member("LoadBalancer")=+k8s:forbidden
	ExternalName string `json:"externalName,omitempty"`
}
