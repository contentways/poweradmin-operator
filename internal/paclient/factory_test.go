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
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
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

			f := &SecretFactory{Reader: builder.Build(), SecretName: secretName}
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

func TestEndpointPolicy(t *testing.T) {
	for _, raw := range []string{"https://localhost", "https://[::1]:8080/pa/", "https://DNS.svc.cluster.local"} {
		require.True(t, validEndpoint(raw, false), raw)
	}
	for _, raw := range []string{"", "relative/path", "//dns", "http://", "https:///dns", "https://bad host", "https://bad_host", "ftp://dns", "https://dns:", "https://dns:65536", "https://dns:0", "https://user:pass@dns", "https://dns?token=private", "https://dns/#fragment", "https://dns/%xx"} {
		require.False(t, validEndpoint(raw, true), raw)
	}
	require.False(t, validEndpoint("http://localhost", false))
	require.True(t, validEndpoint("http://localhost", true))
}

func TestNamespaceRotationAndRedirects(t *testing.T) {
	ctx := t.Context()
	auth := make(chan string, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth <- r.Header.Get("Authorization")
		if r.URL.Path == "/redirected" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "/redirected", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	data := func(key string) map[string][]byte {
		return map[string][]byte{"POWERADMIN_URL": []byte(server.URL), "POWERADMIN_API_KEY": []byte(key)}
	}
	a := secret("custom", "a", data("first"))
	b := secret("custom", "b", data("other"))
	c := fake.NewClientBuilder().WithObjects(a, b).Build()
	f := SecretFactory{Reader: c, SecretName: "custom"}
	_, err := f.ClientForNamespace(ctx, "a")
	require.Error(t, err)
	f.AllowHTTP = true
	check := func(ns, key string) {
		t.Helper()
		pa, err := f.ClientForNamespace(ctx, ns)
		require.NoError(t, err)
		_, _, err = pa.Zone.GetByName(ctx, "example.org")
		require.ErrorContains(t, err, "redirects are disabled")
		require.Len(t, auth, 1)
		require.Equal(t, "Bearer "+key, <-auth)
	}
	check("a", "first")
	check("b", "other")
	require.NoError(t, c.Get(ctx, client.ObjectKeyFromObject(a), a))
	a.Data = data("rotated")
	require.NoError(t, c.Update(ctx, a))
	check("a", "rotated")
	check("b", "other")
}

func TestSecretReadFailure(t *testing.T) {
	denied := apierrors.NewForbidden(corev1.Resource("secrets"), "custom", nil)
	c := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			return denied
		},
	}).Build()
	f := SecretFactory{Reader: c, SecretName: "custom"}
	_, err := f.ClientForNamespace(t.Context(), "a")
	require.ErrorIs(t, err, denied)
	for _, raw := range []string{"https://user:private@dns", "https://dns?private", "https://private:bad"} {
		f.Reader = fake.NewClientBuilder().WithObjects(secret("custom", "a", map[string][]byte{"POWERADMIN_URL": []byte(raw), "POWERADMIN_API_KEY": []byte("private")})).Build()
		_, err = f.ClientForNamespace(t.Context(), "a")
		require.Error(t, err)
		require.False(t, strings.Contains(err.Error(), "private"))
	}
}
