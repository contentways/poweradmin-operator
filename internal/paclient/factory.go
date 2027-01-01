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
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	pa "contentways.dev/contentways/poweradmin-go/v2/poweradmin"
)

var (
	ErrInvalidKey      = errors.New("missing or invalid POWERADMIN_API_KEY")
	ErrInvalidEndpoint = errors.New("missing or invalid POWERADMIN_URL (HTTPS required unless --allow-http is enabled)")
)

// Factory returns a Poweradmin API client for a given namespace. Tests inject a
// fake implementation in place of SecretFactory.
type Factory interface {
	ClientForNamespace(ctx context.Context, namespace string) (*pa.Client, error)
}

// SecretFactory reads Poweradmin credentials from a Secret in the reconciled
// object's namespace and builds an API client from them.
type SecretFactory struct {
	Reader     client.Reader
	AllowHTTP  bool
	SecretName string
}

// ClientForNamespace fetches the credentials Secret and constructs a client.
func (f *SecretFactory) ClientForNamespace(ctx context.Context, namespace string) (*pa.Client, error) {
	secret := &corev1.Secret{}
	if err := f.Reader.Get(ctx, types.NamespacedName{
		Name:      f.SecretName,
		Namespace: namespace,
	}, secret); err != nil {
		return nil, fmt.Errorf("get credentials secret %q in namespace %q: %w", f.SecretName, namespace, err)
	}

	base := string(secret.Data["POWERADMIN_URL"])
	key := string(secret.Data["POWERADMIN_API_KEY"])
	if strings.TrimSpace(key) == "" || strings.ContainsAny(key, "\r\n") {
		return nil, ErrInvalidKey
	}
	if !validEndpoint(base, f.AllowHTTP) {
		return nil, ErrInvalidEndpoint
	}

	// Do not forward credentials or replay writes through redirects.
	return pa.NewClient(pa.WithBaseURL(base), pa.WithAPIKey(key), pa.WithHTTPClient(&http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("poweradmin redirects are disabled")
		},
	}))
}

// A deployment path is allowed, but credentials and query parameters are not.
func validEndpoint(raw string, allowHTTP bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || strings.ContainsAny(raw, "?#") ||
		(u.Scheme != "https" && (!allowHTTP || u.Scheme != "http")) {
		return false
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil && len(validation.IsDNS1123Subdomain(strings.ToLower(host))) != 0 {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.ParseUint(u.Port(), 10, 16)
		return err == nil && port > 0
	}
	return !strings.HasSuffix(u.Host, ":")
}
