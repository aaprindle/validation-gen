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

package simple

import (
	"testing"

	"k8s.io/apimachinery/pkg/util/validation/field"
)

func Test(t *testing.T) {
	st := localSchemeBuilder.Test(t)

	// Valid: ClusterIP mode with optional clusterIPs set
	st.Value(&ServiceSpec{Type: ServiceTypeClusterIP, ClusterIPs: []string{"10.0.0.1"}}).ExpectValid()

	// Valid: ClusterIP mode with clusterIPs not set
	st.Value(&ServiceSpec{Type: ServiceTypeClusterIP}).ExpectValid()

	// Valid: NodePort mode with clusterIPs set
	st.Value(&ServiceSpec{Type: ServiceTypeNodePort, ClusterIPs: []string{"10.0.0.1"}}).ExpectValid()

	// Valid: LoadBalancer mode with clusterIPs set
	st.Value(&ServiceSpec{Type: ServiceTypeLoadBalancer, ClusterIPs: []string{"10.0.0.1"}}).ExpectValid()

	// Valid: ExternalName mode with externalName set
	st.Value(&ServiceSpec{Type: ServiceTypeExternalName, ExternalName: "example.com"}).ExpectValid()

	// Invalid: ExternalName mode with clusterIPs set (forbidden)
	st.Value(&ServiceSpec{Type: ServiceTypeExternalName, ExternalName: "example.com", ClusterIPs: []string{"10.0.0.1"}}).
		ExpectMatches(field.ErrorMatcher{}.ByType().ByField().ByDetailSubstring().ByOrigin(), field.ErrorList{
			field.Forbidden(field.NewPath("clusterIPs"), "may not be specified when").WithOrigin("mode"),
		})

	// Invalid: ExternalName mode without externalName (required)
	st.Value(&ServiceSpec{Type: ServiceTypeExternalName}).
		ExpectMatches(field.ErrorMatcher{}.ByType().ByField().ByDetailSubstring().ByOrigin(), field.ErrorList{
			field.Required(field.NewPath("externalName"), "must be specified when").WithOrigin("mode"),
		})

	// Invalid: ClusterIP mode with externalName set (forbidden)
	st.Value(&ServiceSpec{Type: ServiceTypeClusterIP, ExternalName: "example.com"}).
		ExpectMatches(field.ErrorMatcher{}.ByType().ByField().ByDetailSubstring().ByOrigin(), field.ErrorList{
			field.Forbidden(field.NewPath("externalName"), "may not be specified when").WithOrigin("mode"),
		})

	// Test validation ratcheting: unchanged invalid state should be valid on update
	st.Value(&ServiceSpec{Type: ServiceTypeExternalName, ClusterIPs: []string{"10.0.0.1"}}).
		OldValue(&ServiceSpec{Type: ServiceTypeExternalName, ClusterIPs: []string{"10.0.0.1"}}).
		ExpectValid()

	st.Value(&ServiceSpec{Type: ServiceTypeExternalName}).
		OldValue(&ServiceSpec{Type: ServiceTypeExternalName}).
		ExpectValid()
}
