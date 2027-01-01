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

const finalizerName = "dns.contentways.org/finalizer"

// DNSZoneReconciler reconciles a DNSZone object.
type DNSZoneReconciler struct {
	client.Client
	apiReader client.Reader
	Scheme    *runtime.Scheme
	// Clients builds a Poweradmin API client for the reconciled namespace.
	Clients paclient.Factory
}

// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnszones,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnszones/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=dns.contentways.org,resources=dnszones/finalizers,verbs=update
// +kubebuilder:rbac:groups="",resources=secrets,resourceNames=poweradmin-credentials,verbs=get

// Reconcile moves the current state of the DNSZone closer to the desired state.
func (r *DNSZoneReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	zone := &dnsv1alpha1.DNSZone{}
	if err := r.Get(ctx, req.NamespacedName, zone); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	paClient, err := r.Clients.ClientForNamespace(ctx, req.Namespace)
	if err != nil {
		reason, message := credentialCondition(err)
		return ctrl.Result{}, r.failed(ctx, zone, reason, message, err)
	}

	if !zone.DeletionTimestamp.IsZero() {
		return r.reconcileDelete(ctx, zone, paClient)
	}

	if !controllerutil.ContainsFinalizer(zone, finalizerName) {
		controllerutil.AddFinalizer(zone, finalizerName)
		if err := r.Update(ctx, zone); err != nil {
			return ctrl.Result{}, fmt.Errorf("add finalizer: %w", err)
		}
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}

	if zone.Status.ZoneID == 0 {
		log.Info("Creating zone in Poweradmin", "zone", zone.Spec.Name)
		return r.reconcileCreate(ctx, zone, paClient)
	}

	log.Info("Updating zone in Poweradmin", "zone", zone.Spec.Name, "id", zone.Status.ZoneID)
	return r.reconcileUpdate(ctx, zone, paClient)
}

func (r *DNSZoneReconciler) reconcileCreate(ctx context.Context, zone *dnsv1alpha1.DNSZone, paClient *poweradmin.Client) (ctrl.Result, error) {
	id, _, err := paClient.Zone.Create(ctx, poweradmin.ZoneCreateOpts{
		Name:    zone.Spec.Name,
		Type:    poweradmin.ZoneType(zone.Spec.Type),
		Masters: zone.Spec.Masters,
	})
	if err != nil {
		return ctrl.Result{}, r.failed(ctx, zone, reasonSyncFailed, "create zone failed", err)
	}

	// Create NS records for each nameserver
	for _, ns := range zone.Spec.Nameservers {
		_, _, err := paClient.Record.Create(ctx, id, poweradmin.RecordCreateOpts{
			Name:    zone.Spec.Name,
			Type:    "NS",
			Content: ns,
			TTL:     3600,
		})
		if err != nil {
			return ctrl.Result{}, r.failed(ctx, zone, reasonSyncFailed, "create NS record failed", err)
		}
	}

	before := zone.DeepCopy()
	zone.Status.ZoneID = id
	markReady(&zone.Status.Conditions, zone.Generation, "Zone created successfully")

	if err := saveStatus(ctx, r.Status(), r.apiReader, before, zone, zoneStatus); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status after create: %w", err)
	}
	return ctrl.Result{RequeueAfter: 5 * time.Minute}, nil
}

func (r *DNSZoneReconciler) reconcileUpdate(ctx context.Context, zone *dnsv1alpha1.DNSZone, paClient *poweradmin.Client) (ctrl.Result, error) {
	zoneType := poweradmin.ZoneType(zone.Spec.Type)
	_, _, err := paClient.Zone.Update(ctx, zone.Status.ZoneID, poweradmin.ZoneUpdateOpts{
		Type:    &zoneType,
		Masters: &zone.Spec.Masters,
	})
	if err != nil {
		if poweradmin.IsNotFound(err) {
			before := zone.DeepCopy()
			zone.Status.ZoneID = 0
			if err := saveStatus(ctx, r.Status(), r.apiReader, before, zone, zoneStatus); err != nil {
				return ctrl.Result{}, fmt.Errorf("reset after external deletion: %w", err)
			}
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, r.failed(ctx, zone, reasonSyncFailed, "update zone failed", err)
	}

	before := zone.DeepCopy()
	markReady(&zone.Status.Conditions, zone.Generation, "Zone synced successfully")

	if err := saveStatus(ctx, r.Status(), r.apiReader, before, zone, zoneStatus); err != nil {
		return ctrl.Result{}, fmt.Errorf("update status after update: %w", err)
	}
	return ctrl.Result{RequeueAfter: 5 * time.Minute}, nil
}

func (r *DNSZoneReconciler) reconcileDelete(ctx context.Context, zone *dnsv1alpha1.DNSZone, paClient *poweradmin.Client) (ctrl.Result, error) {
	log := logf.FromContext(ctx)

	if zone.Status.ZoneID != 0 {
		log.Info("Deleting zone from Poweradmin", "zone", zone.Spec.Name, "id", zone.Status.ZoneID)
		_, err := paClient.Zone.Delete(ctx, zone.Status.ZoneID)
		if err != nil && !poweradmin.IsNotFound(err) {
			return ctrl.Result{}, r.failed(ctx, zone, reasonDeleteFailed, "delete zone failed", err)
		}
	}

	controllerutil.RemoveFinalizer(zone, finalizerName)
	if err := r.Update(ctx, zone); err != nil {
		return ctrl.Result{}, fmt.Errorf("remove finalizer: %w", err)
	}

	log.Info("Zone deleted", "zone", zone.Spec.Name)
	return ctrl.Result{}, nil
}

func zoneStatus(obj *dnsv1alpha1.DNSZone) dnsv1alpha1.DNSZoneStatus {
	return obj.Status
}

func (r *DNSZoneReconciler) failed(ctx context.Context, obj *dnsv1alpha1.DNSZone, reason, message string, cause error) error {
	before := obj.DeepCopy()
	markFailed(&obj.Status.Conditions, obj.Generation, reason, message)
	return failure(message, cause, saveStatus(ctx, r.Status(), r.apiReader, before, obj, zoneStatus))
}

// SetupWithManager sets up the controller with the Manager.
func (r *DNSZoneReconciler) SetupWithManager(mgr ctrl.Manager) error {
	r.apiReader = mgr.GetAPIReader()
	return ctrl.NewControllerManagedBy(mgr).
		For(&dnsv1alpha1.DNSZone{}).
		Named("dnszone").
		Complete(r)
}
