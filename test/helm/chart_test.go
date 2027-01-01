/*
Copyright 2026 Patrick Omland.
SPDX-License-Identifier: Apache-2.0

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

package helm

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/yaml"
)

func TestChart(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("install Helm to test chart rendering")
	}
	for _, tc := range []struct {
		release, secret string
		http            bool
		flags           []string
	}{
		{"poweradmin-operator", "poweradmin-credentials", false, nil},
		{strings.Repeat("a", 53), "custom-secret", true, []string{"--set", "poweradmin.credentialsSecretName=custom-secret,poweradmin.allowHTTP=true"}},
		{"legacy", "legacy-secret", false, []string{"--set-string", "controllerManager.manager.args[0]=--credentials-secret-name=legacy-secret"}},
		{"override", "poweradmin-credentials", false, []string{"--set-string", "fullnameOverride=" + strings.Repeat("x", 80)}},
	} {
		t.Run(tc.release, func(t *testing.T) {
			args := append([]string{"template", tc.release, "../../chart"}, tc.flags...)
			out, err := exec.CommandContext(t.Context(), "helm", args...).CombinedOutput()
			require.NoError(t, err, string(out))
			var deploy appsv1.Deployment
			var service corev1.Service
			var rules []rbacv1.PolicyRule
			for doc := range strings.SplitSeq(string(out), "---\n") {
				if strings.TrimSpace(doc) == "" {
					continue
				}
				var obj unstructured.Unstructured
				require.NoError(t, yaml.UnmarshalStrict([]byte(doc), &obj.Object))
				require.NotEmpty(t, obj.GetName())
				require.LessOrEqual(t, len(obj.GetName()), 63, obj.GetName())
				switch obj.GetKind() {
				case "Service":
					require.NoError(t, yaml.Unmarshal([]byte(doc), &service))
				case "Deployment":
					require.NoError(t, yaml.Unmarshal([]byte(doc), &deploy))
				case "ClusterRole":
					var role rbacv1.ClusterRole
					require.NoError(t, yaml.Unmarshal([]byte(doc), &role))
					for _, rule := range role.Rules {
						for _, resource := range rule.Resources {
							if resource == "secrets" {
								rules = append(rules, rule)
							}
						}
					}
				}
			}
			require.Len(t, rules, 1)
			require.Equal(t, []string{"get"}, rules[0].Verbs)
			require.Equal(t, []string{tc.secret}, rules[0].ResourceNames)
			require.NotEmpty(t, service.Spec.Selector)
			require.Equal(t, service.Spec.Selector, deploy.Spec.Template.Labels)
			require.Equal(t, service.Spec.Selector, deploy.Spec.Selector.MatchLabels)
			require.Len(t, deploy.Spec.Template.Spec.Containers, 1)
			flags := deploy.Spec.Template.Spec.Containers[0].Args
			require.Contains(t, flags, "--credentials-secret-name="+tc.secret)
			if tc.http {
				require.Contains(t, flags, "--allow-http")
			} else {
				require.NotContains(t, flags, "--allow-http")
			}
			if tc.release == "poweradmin-operator" {
				require.Equal(t, "poweradmin-operator-controller-manager-metrics-service", service.Name)
			}
		})
	}
}
