package kubernetes

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/containers/kubernetes-mcp-server/pkg/api"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/yaml"
)

// KubectlExec executes a kubectl-like command with the given arguments
// Supported commands: get, describe, apply, delete, create
func (c *Core) KubectlExec(ctx context.Context, command []string, namespace, resourceContent string) (string, error) {
	if len(command) == 0 {
		return "", fmt.Errorf("command cannot be empty")
	}

	verb := command[0]
	args := command[1:]

	switch verb {
	case "get":
		return c.kubectlGet(ctx, args, namespace)
	case "describe":
		return c.kubectlDescribe(ctx, args, namespace)
	case "apply":
		return c.kubectlApply(ctx, args, namespace, resourceContent)
	case "delete":
		return c.kubectlDelete(ctx, args, namespace)
	case "create":
		return c.kubectlCreate(ctx, args, namespace, resourceContent)
	default:
		return "", fmt.Errorf("unsupported kubectl command: %s", verb)
	}
}

func (c *Core) kubectlGet(ctx context.Context, args []string, namespace string) (string, error) {
	if len(args) < 1 {
		return "", fmt.Errorf("get command requires a resource type")
	}

	resourceType := args[0]
	var name string
	if len(args) > 1 {
		name = args[1]
	}

	gvk, err := c.parseResourceType(resourceType)
	if err != nil {
		return "", err
	}

	if name != "" {
		return c.getResource(ctx, gvk, namespace, name)
	}

	return c.listResources(ctx, gvk, namespace)
}

func (c *Core) kubectlDescribe(ctx context.Context, args []string, namespace string) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("describe command requires resource type and name")
	}

	resourceType := args[0]
	name := args[1]

	gvk, err := c.parseResourceType(resourceType)
	if err != nil {
		return "", err
	}

	result, err := c.describeResource(ctx, gvk, namespace, name)
	if err != nil {
		return "", fmt.Errorf("failed to describe resource: %w", err)
	}
	return result, nil
}

func (c *Core) kubectlApply(ctx context.Context, args []string, namespace, resourceContent string) (string, error) {
	if resourceContent == "" {
		return "", fmt.Errorf("apply command requires resource content")
	}

	resources, err := c.ResourcesCreateOrUpdate(ctx, resourceContent)
	if err != nil {
		return "", err
	}

	result := "Applied resources:\n"
	for _, r := range resources {
		result += fmt.Sprintf("- %s/%s\n", r.GetKind(), r.GetName())
	}
	return result, nil
}

func (c *Core) kubectlDelete(ctx context.Context, args []string, namespace string) (string, error) {
	if len(args) < 2 {
		return "", fmt.Errorf("delete command requires resource type and name")
	}

	resourceType := args[0]
	name := args[1]

	gvk, err := c.parseResourceType(resourceType)
	if err != nil {
		return "", err
	}

	if namespaced, nsErr := c.isNamespaced(gvk); nsErr == nil && namespaced {
		namespace = c.NamespaceOrDefault(namespace)
	}

	err = c.ResourcesDelete(ctx, gvk, namespace, name, nil)
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("deleted %s/%s", resourceType, name), nil
}

func (c *Core) kubectlCreate(ctx context.Context, args []string, namespace, resourceContent string) (string, error) {
	if resourceContent == "" {
		return "", fmt.Errorf("create command requires resource content")
	}

	resources, err := c.resourcesCreate(ctx, resourceContent, namespace)
	if err != nil {
		return "", err
	}

	result := "Created resources:\n"
	for _, r := range resources {
		result += fmt.Sprintf("- %s/%s\n", r.GetKind(), r.GetName())
	}
	return result, nil
}

func (c *Core) resourcesCreate(ctx context.Context, resourceContent, namespace string) ([]*unstructured.Unstructured, error) {
	separator := regexp.MustCompile(`\r?\n---\r?\n`)
	resources := separator.Split(resourceContent, -1)
	var parsedResources []*unstructured.Unstructured
	for _, r := range resources {
		var obj unstructured.Unstructured
		if err := yaml.NewYAMLToJSONDecoder(strings.NewReader(r)).Decode(&obj); err != nil {
			return nil, err
		}

		delete(obj.Object, "status")

		parsedResources = append(parsedResources, &obj)
	}

	var createdResources []*unstructured.Unstructured
	for _, obj := range parsedResources {
		gvk := obj.GroupVersionKind()
		gvr, err := c.resourceFor(&gvk)
		if err != nil {
			return nil, err
		}

		ns := obj.GetNamespace()
		if ns == "" && namespace != "" {
			ns = namespace
		}
		if namespaced, nsErr := c.isNamespaced(&gvk); nsErr == nil && namespaced {
			ns = c.NamespaceOrDefault(ns)
		}

		createdObj, err := c.DynamicClient().Resource(*gvr).Namespace(ns).Create(ctx, obj, metav1.CreateOptions{})
		if err != nil {
			return nil, fmt.Errorf("failed to create resource %s/%s: %w", obj.GetKind(), obj.GetName(), err)
		}
		createdResources = append(createdResources, createdObj)

		if gvk.Kind == "CustomResourceDefinition" {
			c.RESTMapper().Reset()
		}
	}
	return createdResources, nil
}

func (c *Core) getResource(ctx context.Context, gvk *schema.GroupVersionKind, namespace, name string) (string, error) {
	obj, err := c.ResourcesGet(ctx, gvk, namespace, name)
	if err != nil {
		return "", err
	}
	return obj.String(), nil
}

func (c *Core) listResources(ctx context.Context, gvk *schema.GroupVersionKind, namespace string) (string, error) {
	options := api.ListOptions{}
	objs, err := c.ResourcesList(ctx, gvk, namespace, options)
	if err != nil {
		return "", err
	}
	return objs.String(), nil
}

func (c *Core) describeResource(ctx context.Context, gvk *schema.GroupVersionKind, namespace, name string) (string, error) {
	obj, err := c.ResourcesGet(ctx, gvk, namespace, name)
	if err != nil {
		return "", err
	}

	result := fmt.Sprintf("Name: %s\n", obj.GetName())
	result += fmt.Sprintf("Namespace: %s\n", obj.GetNamespace())
	result += fmt.Sprintf("Kind: %s\n", obj.GetKind())
	result += fmt.Sprintf("API Version: %s\n", obj.GetAPIVersion())
	result += fmt.Sprintf("Labels: %v\n", obj.GetLabels())
	result += fmt.Sprintf("Annotations: %v\n", obj.GetAnnotations())
	result += fmt.Sprintf("Creation Timestamp: %s\n", obj.GetCreationTimestamp().String())

	// Add spec if present
	if spec, ok := obj.Object["spec"]; ok {
		result += fmt.Sprintf("\nSpec:\n%v\n", spec)
	}

	// Add status if present
	if status, ok := obj.Object["status"]; ok {
		result += fmt.Sprintf("\nStatus:\n%v\n", status)
	}

	return result, nil
}

func (c *Core) parseResourceType(resourceType string) (*schema.GroupVersionKind, error) {
	// Simple mapping for common resource types
	resourceMap := map[string]schema.GroupVersionKind{
		"pods":          {Group: "", Version: "v1", Kind: "Pod"},
		"pod":           {Group: "", Version: "v1", Kind: "Pod"},
		"services":      {Group: "", Version: "v1", Kind: "Service"},
		"service":       {Group: "", Version: "v1", Kind: "Service"},
		"deployments":   {Group: "apps", Version: "v1", Kind: "Deployment"},
		"deployment":    {Group: "apps", Version: "v1", Kind: "Deployment"},
		"namespaces":    {Group: "", Version: "v1", Kind: "Namespace"},
		"namespace":     {Group: "", Version: "v1", Kind: "Namespace"},
		"nodes":         {Group: "", Version: "v1", Kind: "Node"},
		"node":          {Group: "", Version: "v1", Kind: "Node"},
		"ingresses":     {Group: "networking.k8s.io", Version: "v1", Kind: "Ingress"},
		"ingress":       {Group: "networking.k8s.io", Version: "v1", Kind: "Ingress"},
		"configmaps":    {Group: "", Version: "v1", Kind: "ConfigMap"},
		"configmap":     {Group: "", Version: "v1", Kind: "ConfigMap"},
		"secrets":       {Group: "", Version: "v1", Kind: "Secret"},
		"secret":        {Group: "", Version: "v1", Kind: "Secret"},
		"statefulsets":  {Group: "apps", Version: "v1", Kind: "StatefulSet"},
		"statefulset":   {Group: "apps", Version: "v1", Kind: "StatefulSet"},
		"daemonsets":    {Group: "apps", Version: "v1", Kind: "DaemonSet"},
		"daemonset":     {Group: "apps", Version: "v1", Kind: "DaemonSet"},
		"replicasets":   {Group: "apps", Version: "v1", Kind: "ReplicaSet"},
		"replicaset":    {Group: "apps", Version: "v1", Kind: "ReplicaSet"},
		"jobs":          {Group: "batch", Version: "v1", Kind: "Job"},
		"job":           {Group: "batch", Version: "v1", Kind: "Job"},
		"cronjobs":      {Group: "batch", Version: "v1", Kind: "CronJob"},
		"cronjob":       {Group: "batch", Version: "v1", Kind: "CronJob"},
		"persistentvolumeclaims": {Group: "", Version: "v1", Kind: "PersistentVolumeClaim"},
		"persistentvolumeclaim":  {Group: "", Version: "v1", Kind: "PersistentVolumeClaim"},
		"persistentvolumes":      {Group: "", Version: "v1", Kind: "PersistentVolume"},
		"persistentvolume":       {Group: "", Version: "v1", Kind: "PersistentVolume"},
		"roles":                  {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "Role"},
		"role":                   {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "Role"},
		"rolebindings":           {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "RoleBinding"},
		"rolebinding":            {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "RoleBinding"},
		"clusterroles":           {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"},
		"clusterrole":            {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"},
		"clusterrolebindings":    {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRoleBinding"},
		"clusterrolebinding":     {Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRoleBinding"},
	}

	gvk, ok := resourceMap[resourceType]
	if ok {
		return &gvk, nil
	}

	// Try to parse as apiVersion/kind format
	var obj unstructured.Unstructured
	err := yaml.NewYAMLToJSONDecoder(strings.NewReader(resourceType)).Decode(&obj)
	if err == nil && obj.GetKind() != "" && obj.GetAPIVersion() != "" {
		return &obj.GroupVersionKind(), nil
	}

	return nil, fmt.Errorf("unknown resource type: %s", resourceType)
}
