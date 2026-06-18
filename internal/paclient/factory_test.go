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

package paclient

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func secret(name, namespace string, data map[string][]byte) *corev1.Secret {
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Data:       data,
	}
}

func TestSecretFactoryClientForNamespace(t *testing.T) {
	const (
		secretName = "poweradmin-credentials"
		namespace  = "default"
	)

	tests := []struct {
		name    string
		objects []*corev1.Secret
		wantErr bool
	}{
		{
			name: "valid credentials",
			objects: []*corev1.Secret{secret(secretName, namespace, map[string][]byte{
				"POWERADMIN_URL":     []byte("https://pa.example.org"),
				"POWERADMIN_API_KEY": []byte("secret-key"),
			})},
			wantErr: false,
		},
		{
			name:    "secret missing",
			objects: nil,
			wantErr: true,
		},
		{
			name: "key missing",
			objects: []*corev1.Secret{secret(secretName, namespace, map[string][]byte{
				"POWERADMIN_URL": []byte("https://pa.example.org"),
			})},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder := fake.NewClientBuilder()
			for _, o := range tt.objects {
				builder = builder.WithObjects(o)
			}

			f := &SecretFactory{Client: builder.Build(), SecretName: secretName}
			c, err := f.ClientForNamespace(context.Background(), namespace)

			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if c == nil {
				t.Fatalf("expected a client, got nil")
			}
		})
	}
}
