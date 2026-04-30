package core

import (
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
	"k8s.io/utils/ptr"

	"github.com/containers/kubernetes-mcp-server/pkg/api"
	"github.com/containers/kubernetes-mcp-server/pkg/kubernetes"
)

func initKubectl() []api.ServerTool {
	return []api.ServerTool{
		{Tool: api.Tool{
			Name:        "kubectl",
			Description: "Execute a custom kubectl-style command to interact with Kubernetes cluster resources. Supported commands: get, describe, apply, delete, create.",
			InputSchema: &jsonschema.Schema{
				Type: "object",
				Properties: map[string]*jsonschema.Schema{
					"command": {
						Type:        "array",
						Description: "kubectl command and arguments to execute. Example: [\"get\", \"pods\", \"-n\", \"default\"] or [\"describe\", \"deployment\", \"myapp\"] or [\"apply\", \"-f\", \"-\"]",
						Items: &jsonschema.Schema{
							Type: "string",
						},
					},
					"namespace": {
						Type:        "string",
						Description: "Optional namespace to execute the command in. If not provided, uses the current context's default namespace.",
					},
					"resource": {
						Type:        "string",
						Description: "Optional YAML/JSON resource content for commands like apply or create.",
					},
				},
				Required: []string{"command"},
			},
			Annotations: api.ToolAnnotations{
				Title:           "Kubectl: Execute Command",
				DestructiveHint: ptr.To(true),
				OpenWorldHint:   ptr.To(true),
			},
		}, Handler: kubectlExec},
	}
}

func kubectlExec(params api.ToolHandlerParams) (*api.ToolCallResult, error) {
	// Parse command array
	cmdSlice, ok := params.GetArguments()["command"].([]interface{})
	if !ok {
		return api.NewToolCallResult("", fmt.Errorf("command parameter must be an array of strings")), nil
	}
	
	command := make([]string, 0, len(cmdSlice))
	for _, cmd := range cmdSlice {
		s, ok := cmd.(string)
		if !ok {
			return api.NewToolCallResult("", fmt.Errorf("command parameter must be an array of strings")), nil
		}
		command = append(command, s)
	}
	
	if len(command) == 0 {
		return api.NewToolCallResult("", fmt.Errorf("command cannot be empty")), nil
	}
	
	// Optional namespace
	namespace, _ := params.GetArguments()["namespace"].(string)
	
	// Optional resource content
	resourceContent, _ := params.GetArguments()["resource"].(string)
	
	// Execute the kubectl command
	result, err := kubernetes.NewCore(params).KubectlExec(params.Context, command, namespace, resourceContent)
	if err != nil {
		return api.NewToolCallResult("", fmt.Errorf("kubectl command failed: %w", err)), nil
	}
	
	return api.NewToolCallResult(result, nil)
}
