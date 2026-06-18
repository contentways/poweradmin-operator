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
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
