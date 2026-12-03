package launcher

import (
	"context"
	"fmt"
	"os"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Kube launches each leg as a Kubernetes Job in a single namespace. The Flight
// pod reaches nats/adsb/operations through in-cluster DNS, so no network wiring
// is needed; a finished Job lingers for ttlSeconds (0 keeps it indefinitely) so
// the "pods coming and going" story stays visible before cleanup.
type Kube struct {
	clientset  kubernetes.Interface
	namespace  string
	ttlSeconds int
}

// NewKube builds a launcher from in-cluster config when running as a pod, falling
// back to the local kubeconfig for out-of-cluster development. An empty namespace
// resolves to the pod's own namespace, then "default".
func NewKube(namespace string, ttlSeconds int) (*Kube, error) {
	cfg, err := restConfig()
	if err != nil {
		return nil, fmt.Errorf("kube config: %w", err)
	}
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("kube client: %w", err)
	}
	return &Kube{clientset: cs, namespace: resolveNamespace(namespace), ttlSeconds: ttlSeconds}, nil
}

func restConfig() (*rest.Config, error) {
	if cfg, err := rest.InClusterConfig(); err == nil {
		return cfg, nil
	}
	// Out-of-cluster: honor KUBECONFIG / ~/.kube/config.
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, &clientcmd.ConfigOverrides{}).ClientConfig()
}

func resolveNamespace(explicit string) string {
	if explicit != "" {
		return explicit
	}
	const saNamespace = "/var/run/secrets/kubernetes.io/serviceaccount/namespace"
	if b, err := os.ReadFile(saNamespace); err == nil {
		if ns := strings.TrimSpace(string(b)); ns != "" {
			return ns
		}
	}
	return "default"
}

// Launch creates a Job for the leg and returns its name.
func (k *Kube) Launch(ctx context.Context, s Spec) (string, error) {
	name := sanitizeDNS1123(s.Name)
	labels := dns1123Labels(s.Labels)

	var ttl *int32
	if k.ttlSeconds > 0 {
		v := int32(k.ttlSeconds)
		ttl = &v
	}
	backoff := int32(0) // a leg either flies or we see it fail; no retries

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: k.namespace,
			Labels:    labels,
		},
		Spec: batchv1.JobSpec{
			BackoffLimit:            &backoff,
			TTLSecondsAfterFinished: ttl,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels},
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{{
						Name:  "flight",
						Image: s.Image,
						Env:   envVars(s.Env),
						Ports: []corev1.ContainerPort{{ContainerPort: 8080, Name: "http"}},
					}},
				},
			},
		},
	}

	created, err := k.clientset.BatchV1().Jobs(k.namespace).Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return "", fmt.Errorf("create job %q: %w", name, err)
	}
	return created.Name, nil
}

// Close is a no-op; the REST client holds no long-lived resources to release.
func (k *Kube) Close() error { return nil }

func envVars(m map[string]string) []corev1.EnvVar {
	out := make([]corev1.EnvVar, 0, len(m))
	for k, v := range m {
		out = append(out, corev1.EnvVar{Name: k, Value: v})
	}
	return out
}

// dns1123Labels keeps only label keys/values Kubernetes will accept, lower-casing
// values so flight numbers like "CNA0101" are legal.
func dns1123Labels(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = sanitizeDNS1123(v)
	}
	return out
}
