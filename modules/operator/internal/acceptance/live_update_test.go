package acceptance

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	paasv1alpha1 "github.com/mirzawho/paas-engine/modules/operator/api/v1alpha1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var errLiveUpdateUID = errors.New("Application update UID could not be confirmed")

// liveUpdateApplication retries only optimistic PATCH conflicts using the
// existing client-go policy. Every attempt re-reads the original identity.
// identityConfirmed preserves h.update's GET/identity versus PATCH diagnostics.
// This function is test-only and never constructs an API client.
func liveUpdateApplication(ctx context.Context, kube client.Client, app *paasv1alpha1.Application, change func(*paasv1alpha1.Application)) (identityConfirmed bool, err error) {
	uid, key := app.UID, client.ObjectKeyFromObject(app)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	if uid == "" {
		return false, errLiveUpdateUID
	}
	var lastConflict error
	err = wait.ExponentialBackoffWithContext(ctx, retry.DefaultRetry, func(ctx context.Context) (bool, error) {
		identityConfirmed = false
		lastConflict = nil
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		current := &paasv1alpha1.Application{}
		if err := kube.Get(ctx, key, current); err != nil {
			return false, err
		}
		if current.UID != uid {
			return false, errLiveUpdateUID
		}
		identityConfirmed = true
		*app = *current
		before := app.DeepCopy()
		change(app)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		patchErr := kube.Patch(ctx, app, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
		if apierrors.IsConflict(patchErr) {
			lastConflict = patchErr
			return false, nil
		}
		return patchErr == nil, patchErr
	})
	if err != nil && ctx.Err() != nil {
		return identityConfirmed, ctx.Err()
	}
	if errors.Is(err, wait.ErrWaitTimeout) && lastConflict != nil {
		return identityConfirmed, lastConflict
	}
	return identityConfirmed, err
}

// TestRetryOnlyLiveOptimisticPATCHConflictsWithinTheSameUID tests the exact
// helper invoked by tagged h.update. Concurrent status writes below are solely
// an in-memory resourceVersion race, not simulated live readiness or acceptance.
func TestRetryOnlyLiveOptimisticPATCHConflictsWithinTheSameUID(t *testing.T) {
	change := func(app *paasv1alpha1.Application) { app.Spec.Resources.Memory = "192Mi" }
	t.Run("normal update once", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
		if err != nil || !confirmed || f.gets != 1 || f.patches != 1 {
			t.Fatal("normal update must perform one confirmed GET and successful PATCH")
		}
		f.assertStored(t, "192Mi", "100m", "")
	})
	t.Run("transient PATCH Conflict refetches and preserves concurrent fields", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		f.beforePatch = func(ctx context.Context, store client.WithWatch, attempt int) error {
			if attempt == 1 {
				f.writeConcurrentStatus(t, ctx, store, true)
			}
			return nil
		}
		confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
		if err != nil || !confirmed {
			t.Errorf("recoverable PATCH Conflict did not converge: %s", liveAPIErrorSummary(err))
		}
		if f.gets != 2 || f.patches != 2 || len(f.patchErrors) != 2 ||
			!apierrors.IsConflict(f.patchErrors[0]) || f.patchErrors[len(f.patchErrors)-1] != nil {
			t.Error("one actual optimistic PATCH Conflict must be followed by a fresh GET and successful PATCH")
		}
		if len(f.versions) != 2 || f.versions[0] == f.versions[len(f.versions)-1] {
			t.Error("retry must lock against the refreshed resourceVersion")
		}
		f.assertStored(t, "192Mi", "250m", "synthetic-concurrent")
	})
	t.Run("persistent PATCH Conflicts exhaust the existing bounded policy", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		f.beforePatch = func(ctx context.Context, store client.WithWatch, attempt int) error {
			if attempt > retry.DefaultRetry.Steps {
				t.Error("attempts exceeded client-go DefaultRetry")
				return errors.New("synthetic nonretryable bound guard")
			}
			f.writeConcurrentStatus(t, ctx, store, false)
			return nil
		}
		start := time.Now()
		confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
		elapsed := time.Since(start)
		if !confirmed || !apierrors.IsConflict(err) || len(f.patchErrors) == 0 || !errors.Is(err, f.patchErrors[len(f.patchErrors)-1]) {
			t.Error("exhaustion must return the final actual PATCH Conflict")
		}
		if f.gets != retry.DefaultRetry.Steps || f.patches != retry.DefaultRetry.Steps {
			t.Error("persistent conflicts must re-fetch and exhaust client-go DefaultRetry, not fail immediately or loop indefinitely")
		}
		if elapsed < time.Duration(retry.DefaultRetry.Steps-1)*retry.DefaultRetry.Duration {
			t.Error("persistent conflicts must use policy backoff rather than a CPU retry loop")
		}
		f.assertStored(t, "128Mi", "100m", "synthetic-concurrent")
	})
	t.Run("replacement UID stops before a second PATCH", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		f.beforePatch = func(ctx context.Context, store client.WithWatch, attempt int) error {
			if attempt == 1 {
				f.writeConcurrentStatus(t, ctx, store, false)
			}
			return nil
		}
		f.afterPatch = func(err error) {
			if f.patches != 1 || !apierrors.IsConflict(err) {
				return
			}
			current := f.stored(t)
			if f.store.Delete(context.Background(), current) != nil {
				t.Fatal("synthetic UID replacement delete failed")
			}
			current.UID = "synthetic-replacement"
			current.ResourceVersion = ""
			current.Spec.Resources.Memory = "256Mi"
			if f.store.Create(context.Background(), current) != nil {
				t.Fatal("synthetic UID replacement create failed")
			}
		}
		confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
		if confirmed || !errors.Is(err, errLiveUpdateUID) || f.gets != 2 || f.patches != 1 {
			t.Error("retry must detect replacement UID on re-fetch and reject it without another PATCH")
		}
		current := f.stored(t)
		if current.UID != "synthetic-replacement" || current.Spec.Resources.Memory != "256Mi" {
			t.Error("replacement Application was modified")
		}
	})
	t.Run("initial empty UID rejected", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		f.request.UID = ""
		confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
		if confirmed || err == nil || f.patches != 0 {
			t.Error("missing original UID must never authorize a PATCH")
		}
		f.assertStored(t, "128Mi", "100m", "")
	})
	resource := schema.GroupResource{Group: paasv1alpha1.GroupVersion.Group, Resource: "applications"}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"GET Conflict", apierrors.NewConflict(resource, "synthetic", errors.New("synthetic read conflict"))},
		{"GET NotFound", apierrors.NewNotFound(resource, "synthetic")},
		{"GET Forbidden", apierrors.NewForbidden(resource, "synthetic", errors.New("synthetic denied"))},
		{"GET transport", errors.New("synthetic read transport")},
		{"GET deadline", context.DeadlineExceeded},
	} {
		t.Run(tc.name+" is not retried", func(t *testing.T) {
			f := newLiveUpdateFixture(t)
			f.getError = tc.err
			confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
			if confirmed || !errors.Is(err, tc.err) || f.gets != 1 || f.patches != 0 {
				t.Error("GET failures must be returned without retry or PATCH, including GET Conflict")
			}
			f.assertStored(t, "128Mi", "100m", "")
		})
	}
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"Forbidden", apierrors.NewForbidden(resource, "synthetic", errors.New("synthetic denied"))},
		{"Invalid", &apierrors.StatusError{ErrStatus: metav1.Status{Code: 422, Reason: metav1.StatusReasonInvalid, Message: "synthetic invalid"}}},
		{"admission denied", &apierrors.StatusError{ErrStatus: metav1.Status{Code: 403, Reason: metav1.StatusReasonForbidden, Message: "synthetic admission denied"}}},
		{"admission failure", &apierrors.StatusError{ErrStatus: metav1.Status{Code: 500, Reason: metav1.StatusReasonInternalError, Message: "synthetic webhook failure"}}},
		{"transport", errors.New("synthetic PATCH transport")},
	} {
		t.Run("PATCH "+tc.name+" is not retried", func(t *testing.T) {
			f := newLiveUpdateFixture(t)
			f.beforePatch = func(context.Context, client.WithWatch, int) error { return tc.err }
			confirmed, err := liveUpdateApplication(context.Background(), f.kube, f.request, change)
			if !confirmed || !errors.Is(err, tc.err) || f.gets != 1 || f.patches != 1 {
				t.Error("nonconflict PATCH error must be returned without retry or false success")
			}
			f.assertStored(t, "128Mi", "100m", "")
		})
	}
	t.Run("canceled before update stops writes", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := liveUpdateApplication(ctx, f.kube, f.request, change)
		if !errors.Is(err, context.Canceled) || f.patches != 0 {
			t.Error("canceled update attempted a PATCH or hid cancellation")
		}
		f.assertStored(t, "128Mi", "100m", "")
	})
	t.Run("canceled between attempts stops writes", func(t *testing.T) {
		f := newLiveUpdateFixture(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f.beforePatch = func(ctx context.Context, store client.WithWatch, attempt int) error {
			if attempt == 1 {
				f.writeConcurrentStatus(t, ctx, store, false)
			}
			return nil
		}
		f.afterPatch = func(err error) {
			if apierrors.IsConflict(err) {
				cancel()
			}
		}
		_, err := liveUpdateApplication(ctx, f.kube, f.request, change)
		if !errors.Is(err, context.Canceled) || f.patches != 1 {
			t.Error("cancellation after Conflict must stop subsequent writes and return cancellation")
		}
		f.assertStored(t, "128Mi", "100m", "synthetic-concurrent")
	})
}

type liveUpdateFixture struct {
	store          client.WithWatch
	kube           client.Client
	request        *paasv1alpha1.Application
	gets, patches  int
	versions       []string
	patchErrors    []error
	getError       error
	beforePatch    func(context.Context, client.WithWatch, int) error
	afterPatch     func(error)
	expectedStatus paasv1alpha1.ApplicationStatus
}

func newLiveUpdateFixture(t *testing.T) *liveUpdateFixture {
	t.Helper()
	scheme := runtime.NewScheme()
	if paasv1alpha1.AddToScheme(scheme) != nil {
		t.Fatal("offline Application scheme setup failed")
	}
	app := &paasv1alpha1.Application{ObjectMeta: metav1.ObjectMeta{
		Name: "synthetic-update", Namespace: "synthetic-namespace", UID: "synthetic-original", ResourceVersion: "1", Generation: 1,
		Annotations: map[string]string{"synthetic.fixture/preserved": "original"},
	}, Spec: paasv1alpha1.ApplicationSpec{Image: "nginx:latest", Resources: paasv1alpha1.Resources{CPU: "100m", Memory: "128Mi"}},
		Status: paasv1alpha1.ApplicationStatus{ObservedGeneration: 1}}
	f := &liveUpdateFixture{request: app.DeepCopy(), expectedStatus: app.DeepCopy().Status}
	f.store = fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&paasv1alpha1.Application{}).WithObjects(app).Build()
	f.kube = interceptor.NewClient(f.store, interceptor.Funcs{
		Get: func(ctx context.Context, store client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			f.gets++
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if f.getError != nil {
				return f.getError
			}
			return store.Get(ctx, key, obj, opts...)
		},
		Patch: func(ctx context.Context, store client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			f.patches++
			if ctx.Err() != nil {
				return ctx.Err()
			}
			data, err := patch.Data(obj)
			var document struct {
				Metadata struct {
					ResourceVersion string `json:"resourceVersion"`
				} `json:"metadata"`
				Status json.RawMessage `json:"status"`
			}
			if err != nil || json.Unmarshal(data, &document) != nil || patch.Type() != types.MergePatchType ||
				document.Metadata.ResourceVersion == "" || document.Metadata.ResourceVersion != obj.GetResourceVersion() || len(document.Status) != 0 {
				t.Fatal("actual helper must send optimistic resourceVersion merge PATCH without status data")
			}
			f.versions = append(f.versions, document.Metadata.ResourceVersion)
			if f.beforePatch != nil {
				err = f.beforePatch(ctx, store, f.patches)
			}
			if err == nil {
				err = store.Patch(ctx, obj, patch, opts...)
			}
			f.patchErrors = append(f.patchErrors, err)
			if f.afterPatch != nil {
				f.afterPatch(err)
			}
			return err
		},
	})
	return f
}

func (f *liveUpdateFixture) stored(t *testing.T) *paasv1alpha1.Application {
	t.Helper()
	var current paasv1alpha1.Application
	if f.store.Get(context.Background(), client.ObjectKeyFromObject(f.request), &current) != nil {
		t.Fatal("offline stored Application unavailable")
	}
	return &current
}

func (f *liveUpdateFixture) writeConcurrentStatus(t *testing.T, ctx context.Context, store client.WithWatch, unrelated bool) {
	t.Helper()
	current := f.stored(t)
	oldVersion := current.ResourceVersion
	current.Status.Conditions = []metav1.Condition{{Type: "Ready", Status: metav1.ConditionFalse, Reason: "OwnershipConflict", ObservedGeneration: 1,
		LastTransitionTime: metav1.NewTime(time.Unix(100+int64(f.patches), 0)), Message: "synthetic concurrent status"}}
	if store.Status().Update(ctx, current) != nil || current.ResourceVersion == oldVersion {
		t.Fatal("offline concurrent status write did not advance resourceVersion")
	}
	f.expectedStatus = current.DeepCopy().Status
	// A second unrelated write also proves a retry preserves fresh fields,
	// rather than resubmitting an old object with only its lock replaced.
	if unrelated {
		current.Spec.Resources.CPU = "250m"
	}
	current.Annotations["synthetic.fixture/concurrent"] = "synthetic-concurrent"
	if store.Update(ctx, current) != nil {
		t.Fatal("offline unrelated field write failed")
	}
}

func (f *liveUpdateFixture) assertStored(t *testing.T, memory, cpu, concurrent string) {
	t.Helper()
	current := f.stored(t)
	if current.Spec.Resources.Memory != memory || current.Spec.Resources.CPU != cpu || current.Spec.Image != "nginx:latest" ||
		current.Annotations["synthetic.fixture/preserved"] != "original" || current.Annotations["synthetic.fixture/concurrent"] != concurrent ||
		!reflect.DeepEqual(current.Status, f.expectedStatus) {
		t.Error("desired spec change or unrelated fields/status were not preserved")
	}
}
