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

// Package paclient builds Poweradmin API clients from credentials stored in a
// Kubernetes Secret. It isolates credential handling from the reconcilers and
// provides the seam that tests replace with a fake.
package paclient

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	pa "contentways.dev/contentways/poweradmin-go/v2/poweradmin"
)

// Factory returns a Poweradmin API client for a given namespace. Tests inject a
// fake implementation in place of SecretFactory.
type Factory interface {
	ClientForNamespace(ctx context.Context, namespace string) (*pa.Client, error)
}

// SecretFactory reads Poweradmin credentials from a Secret in the reconciled
// object's namespace and builds an API client from them.
type SecretFactory struct {
	Client     client.Client
	SecretName string
}

// ClientForNamespace fetches the credentials Secret and constructs a client.
func (f *SecretFactory) ClientForNamespace(ctx context.Context, namespace string) (*pa.Client, error) {
	secret := &corev1.Secret{}
	if err := f.Client.Get(ctx, types.NamespacedName{
		Name:      f.SecretName,
		Namespace: namespace,
	}, secret); err != nil {
		return nil, fmt.Errorf("get credentials secret %q in namespace %q: %w", f.SecretName, namespace, err)
	}

	url := string(secret.Data["POWERADMIN_URL"])
	apiKey := string(secret.Data["POWERADMIN_API_KEY"])
	if url == "" || apiKey == "" {
		return nil, fmt.Errorf("secret %q in namespace %q must contain POWERADMIN_URL and POWERADMIN_API_KEY", f.SecretName, namespace)
	}

	return pa.NewClient(pa.WithBaseURL(url), pa.WithAPIKey(apiKey))
}
