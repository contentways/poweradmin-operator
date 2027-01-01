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

package controller

import (
	"context"
	"errors"
	"testing"

	dns "contentways.dev/contentways/poweradmin-operator/api/v1alpha1"
	"contentways.dev/contentways/poweradmin-operator/internal/paclient"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStatusConflict(t *testing.T) {
	for _, tc := range []struct {
		name              string
		currentID         int
		replaced, wantErr bool
	}{
		{"metadata only", 0, false, false},
		{"already persisted", 12, false, false},
		{"other writer", 37, false, true},
		{"new object", 0, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := runtime.NewScheme()
			require.NoError(t, dns.AddToScheme(scheme))
			before := &dns.DNSZone{ObjectMeta: metav1.ObjectMeta{Name: "test", Namespace: "default", ResourceVersion: "1", UID: "first"}}
			current := before.DeepCopy()
			current.ResourceVersion = "2"
			current.Status.ZoneID = tc.currentID
			if tc.replaced {
				current.UID = "second"
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(current).WithObjects(current).Build()
			desired := before.DeepCopy()
			desired.Status.ZoneID = 12
			err := saveStatus(t.Context(), c.Status(), c, before, desired, zoneStatus)
			want := 12
			if tc.wantErr {
				require.Error(t, err)
				want = tc.currentID
			} else {
				require.NoError(t, err)
			}
			actual := &dns.DNSZone{}
			require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(before), actual))
			require.Equal(t, want, actual.Status.ZoneID)
		})
	}
}

func TestFailurePreservesCausesAndSkipsUnchangedStatus(t *testing.T) {
	cause := errors.New("private server response")
	denied := apierrors.NewForbidden(dns.GroupVersion.WithResource("dnsrecords").GroupResource(), "example", errors.New("private status"))
	writes := 0
	c := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{
		SubResourceUpdate: func(context.Context, client.Client, string, client.Object, ...client.SubResourceUpdateOption) error {
			writes++
			return denied
		},
	}).Build()
	r := DNSRecordReconciler{Client: c, apiReader: c}
	obj := &dns.DNSRecord{ObjectMeta: metav1.ObjectMeta{Generation: 7}}
	err := r.failed(t.Context(), obj, reasonSyncFailed, "update record failed", cause)
	require.ErrorIs(t, err, cause)
	require.ErrorIs(t, err, denied)
	require.NotContains(t, err.Error(), "private")
	require.Len(t, obj.Status.Conditions, 1)
	cond := obj.Status.Conditions[0]
	require.Equal(t, "update record failed", cond.Message)
	require.Equal(t, int64(7), cond.ObservedGeneration)
	require.Equal(t, metav1.ConditionFalse, cond.Status)
	require.Equal(t, 1, writes)
	// A later reconciliation with an identical persisted condition needs no write.
	err = r.failed(t.Context(), obj.DeepCopy(), reasonSyncFailed, "update record failed", cause)
	require.ErrorIs(t, err, cause)
	require.NotErrorIs(t, err, denied)
	require.Equal(t, 1, writes)
}

func TestCredentialCondition(t *testing.T) {
	resource := dns.GroupVersion.WithResource("secrets").GroupResource()
	for _, tc := range []struct {
		err    error
		reason string
	}{
		{paclient.ErrInvalidKey, "InvalidCredentials"},
		{paclient.ErrInvalidEndpoint, "InvalidCredentials"},
		{apierrors.NewForbidden(resource, "private", nil), "CredentialsForbidden"},
		{apierrors.NewNotFound(resource, "private"), "CredentialsNotFound"},
		{errors.New("private"), "CredentialsUnavailable"},
	} {
		reason, message := credentialCondition(tc.err)
		require.Equal(t, tc.reason, reason)
		require.NotContains(t, message, "private")
	}
}

func TestConflictRefreshBypassesCache(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, dns.AddToScheme(scheme))
	obj := &dns.DNSRecord{ObjectMeta: metav1.ObjectMeta{Name: "record", Namespace: "default", ResourceVersion: "1", UID: "original"}}
	fresh := obj.DeepCopy()
	fresh.ResourceVersion = "2"
	direct := fake.NewClientBuilder().WithScheme(scheme).WithObjects(fresh).Build()
	cached := fake.NewClientBuilder().WithScheme(scheme).WithObjects(fresh).WithStatusSubresource(fresh).WithInterceptorFuncs(interceptor.Funcs{
		Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
			t.Fatal("conflict refresh used cached client")
			return nil
		},
	}).Build()
	r := DNSRecordReconciler{Client: cached, apiReader: direct}
	cause := errors.New("upstream error")
	err := r.failed(t.Context(), obj, reasonSyncFailed, "update record failed", cause)
	require.ErrorIs(t, err, cause)
	require.EqualError(t, err, "update record failed")
	require.NotEqual(t, "1", obj.ResourceVersion)
}
