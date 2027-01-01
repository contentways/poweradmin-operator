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
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	poweradmin "contentways.dev/contentways/poweradmin-go/v2/poweradmin"
	dnsv1alpha1 "contentways.dev/contentways/poweradmin-operator/api/v1alpha1"
	"contentways.dev/contentways/poweradmin-operator/internal/paclient"
)

const recordFinalizerName = "dns.contentways.org/record-finalizer"

// DNSRecordReconciler reconciles a DNSRecord object.
type DNSRecordReconciler struct {
	client.Client
	apiReader client.Reader
	Scheme    *runtime.Scheme
	// Clients builds a Poweradmin API client for the reconciled namespace.
	Clients paclient.Factory
}

// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnsrecords,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnsrecords/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnsrecords/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,resourceNames=poweradmin-credentials,verbs=get

// Reconcile moves the current state of the DNSRecord closer to the desired state.
func (r *DNSRecordReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	record := &dnsv1alpha1.DNSRecord{}
	if err := r.Get(ctx, req.NamespacedName, record); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	paClient, err := r.Clients.ClientForNamespace(ctx, req.Namespace)
	if err != nil {
		reason, message := credentialCondition(err)
		return ctrl.Result{}, r.failed(ctx, record, reason, message, err)
	}

	if !record.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, record, paClient)
	}

	if !controllerutil.ContainsFinalizer(record, recordFinalizerName) {
		controllerutil.AddFinalizer(record, recordFinalizerName)
		if err := r.Update(ctx, record); err != nil {
			return ctrl.Result{}, fmt.Errorf("add finalizer: %w", err)
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	zoneID, err := r.resolveZoneID(ctx, record.Spec.ZoneName, paClient)
	if err != nil {
		return ctrl.Result{}, r.failed(ctx, record, "ZoneNotFound", "resolve zone failed", err)
	}

	if record.Status.RecordID == "" {
		log.Info("Creating record in Poweradmin", "zone", record.Spec.ZoneName, "name", record.Spec.Name, "type", record.Spec.Type)
		return r.reconcileCreate(ctx, record, zoneID, paClient)
	}

	log.Info("Updating record in Poweradmin", "zone", record.Spec.ZoneName, "name", record.Spec.Name, "id", record.Status.RecordID)
	return r.reconcileUpdate(ctx, record, paClient)
}

func (r *DNSRecordReconciler) reconcileCreate(ctx context.Context, record *dnsv1alpha1.DNSRecord, zoneID int, paClient *poweradmin.Client) (ctrl.Result, error) {
	id, _, err := paClient.Record.Create(ctx, zoneID, poweradmin.RecordCreateOpts{
		Name:     record.Spec.Name,
		Type:     record.Spec.Type,
		Content:  record.Spec.Content,
		TTL:      record.Spec.TTL,
		Priority: record.Spec.Priority,
		Disabled: record.Spec.Disabled,
	})
	if err != nil {
		return ctrl.Result{}, r.failed(ctx, record, reasonSyncFailed, "create record failed", err)
	}

	before := record.DeepCopy()
	record.Status.RecordID = id
	record.Status.ZoneID = zoneID
	markReady(&record.Status.Conditions, record.Generation, "Record created successfully")

	if err := saveStatus(ctx, r.Status(), r.apiReader, before, record, recordStatus); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status after create: %w", err)
	}
	return ctrl.Result{RequeueAfter: 5 * time.Minute}, nil
}

func (r *DNSRecordReconciler) reconcileUpdate(ctx context.Context, record *dnsv1alpha1.DNSRecord, paClient *poweradmin.Client) (ctrl.Result, error) {
	_, _, err := paClient.Record.Update(ctx, record.Status.ZoneID, record.Status.RecordID, poweradmin.RecordUpdateOpts{
		Name:    record.Spec.Name,
		Type:    record.Spec.Type,
		Content: record.Spec.Content,
		TTL:     &record.Spec.TTL,
	})
	if err != nil {
		if poweradmin.IsNotFound(err) {
			before := record.DeepCopy()
			record.Status.RecordID = ""
			record.Status.ZoneID = 0
			if err := saveStatus(ctx, r.Status(), r.apiReader, before, record, recordStatus); err != nil {
				return ctrl.Result{}, fmt.Errorf("reset after external deletion: %w", err)
			}
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, r.failed(ctx, record, reasonSyncFailed, "update record failed", err)
	}

	before := record.DeepCopy()
	markReady(&record.Status.Conditions, record.Generation, "Record synced successfully")

	if err := saveStatus(ctx, r.Status(), r.apiReader, before, record, recordStatus); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status after update: %w", err)
	}
	return ctrl.Result{RequeueAfter: 5 * time.Minute}, nil
}

func (r *DNSRecordReconciler) reconcileDelete(ctx context.Context, record *dnsv1alpha1.DNSRecord, paClient *poweradmin.Client) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	if record.Status.RecordID != "" {
		log.Info("Deleting record from Poweradmin", "name", record.Spec.Name, "id", record.Status.RecordID)
		_, err := paClient.Record.Delete(ctx, record.Status.ZoneID, record.Status.RecordID)
		if err != nil && !poweradmin.IsNotFound(err) {
			return ctrl.Result{}, r.failed(ctx, record, reasonDeleteFailed, "delete record failed", err)
		}
	}

	controllerutil.RemoveFinalizer(record, recordFinalizerName)
	if err := r.Update(ctx, record); err != nil {
		return ctrl.Result{}, fmt.Errorf("remove finalizer: %w", err)
	}

	log.Info("Record deleted", "name", record.Spec.Name)
	return ctrl.Result{}, nil
}

func (r *DNSRecordReconciler) resolveZoneID(ctx context.Context, zoneName string, paClient *poweradmin.Client) (int, error) {
	zone, _, err := paClient.Zone.GetByName(ctx, zoneName)
	if err != nil {
		return 0, err
	}
	return zone.ID, nil
}

func recordStatus(obj *dnsv1alpha1.DNSRecord) dnsv1alpha1.DNSRecordStatus {
	return obj.Status
}

func (r *DNSRecordReconciler) failed(ctx context.Context, obj *dnsv1alpha1.DNSRecord, reason, message string, cause error) error {
	before := obj.DeepCopy()
	markFailed(&obj.Status.Conditions, obj.Generation, reason, message)
	return failure(message, cause, saveStatus(ctx, r.Status(), r.apiReader, before, obj, recordStatus))
}

// SetupWithManager sets up the controller with the Manager.
func (r *DNSRecordReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.apiReader = mgr.GetAPIReader()
	return ctrl.NewControllerManagedBy(mgr).
		For(&dnsv1alpha1.DNSRecord{}).
		Named("dnsrecord").
		Complete(r)
}
