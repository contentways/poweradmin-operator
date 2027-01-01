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
	"sync/atomic"

	poweradmin "contentways.dev/contentways/poweradmin-go/v2/poweradmin"
)

// fakeFactory implements paclient.Factory and returns a fixed client wired to
// the test mocks, bypassing Secret lookups.
type fakeFactory struct {
	client atomic.Pointer[poweradmin.Client]
}

func (f *fakeFactory) ClientForNamespace(context.Context, string) (*poweradmin.Client, error) {
	return f.client.Load(), nil
}

// Each spec owns its mocks. Ongoing reconciliations can finish on the old client.
func (f *fakeFactory) reset() (*MockZoneClient, *MockRecordClient) {
	zone, record := &MockZoneClient{}, &MockRecordClient{}
	f.client.Store(&poweradmin.Client{Zone: zone, Record: record})
	return zone, record
}
