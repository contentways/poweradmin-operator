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

	"contentways.dev/contentways/poweradmin-operator/internal/paclient"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	conditionReady = "Ready"

	reasonSynced       = "Synced"
	reasonSyncFailed   = "SyncFailed"
	reasonDeleteFailed = "DeleteFailed"
)

// markReady sets the Ready condition to True on the given conditions slice.
func markReady(conds *[]metav1.Condition, generation int64, message string) {
	meta.SetStatusCondition(conds, metav1.Condition{
		Type:               conditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             reasonSynced,
		Message:            message,
		ObservedGeneration: generation,
	})
}

// markFailed sets the Ready condition to False on the given conditions slice.
func markFailed(conds *[]metav1.Condition, generation int64, reason, message string) {
	meta.SetStatusCondition(conds, metav1.Condition{
		Type:               conditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: generation,
	})
}

// Only expose known diagnostics, never the underlying Secret or API response.
func credentialCondition(err error) (string, string) {
	switch {
	case errors.Is(err, paclient.ErrInvalidEndpoint):
		return "InvalidCredentials", paclient.ErrInvalidEndpoint.Error()
	case errors.Is(err, paclient.ErrInvalidKey):
		return "InvalidCredentials", paclient.ErrInvalidKey.Error()
	case apierrors.IsForbidden(err):
		return "CredentialsForbidden", "Access to the Poweradmin credentials Secret was denied"
	case apierrors.IsNotFound(err):
		return "CredentialsNotFound", "Poweradmin credentials Secret not found"
	default:
		return "CredentialsUnavailable", "Cannot load Poweradmin credentials"
	}
}

// Keep both causes available to errors.Is without logging API response bodies,
// URLs or sensitive details supplied by an external server.
type syncError struct {
	message string
	cause   error
}

func (e *syncError) Error() string { return e.message }
func (e *syncError) Unwrap() error { return e.cause }

func failure(message string, cause, statusErr error) error {
	if statusErr != nil {
		message += " (also failed to persist status)"
	}
	return &syncError{message: message, cause: errors.Join(cause, statusErr)}
}

// Retry only the status write. A metadata change must not repeat a successful
// external create, and another writer's status must never be overwritten.
func saveStatus[O, S any, T interface {
	*O
	client.Object
}](ctx context.Context, writer client.SubResourceWriter, reader client.Reader, before, desired T, status func(T) S) error {
	if equality.Semantic.DeepEqual(status(before), status(desired)) {
		return nil
	}
	var conflict error
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if conflict != nil {
			latest := T(new(O))
			// The informer cache may still hold the version that just conflicted.
			if err := reader.Get(ctx, client.ObjectKeyFromObject(before), latest); err != nil {
				return err
			}
			if latest.GetUID() != before.GetUID() {
				return errors.New("object replaced while updating status")
			}
			if equality.Semantic.DeepEqual(status(latest), status(desired)) {
				return nil
			}
			if !equality.Semantic.DeepEqual(status(latest), status(before)) {
				return conflict
			}
			desired.SetResourceVersion(latest.GetResourceVersion())
		}
		conflict = writer.Update(ctx, desired)
		return conflict
	})
}
