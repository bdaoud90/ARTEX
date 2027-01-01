package sandbox

import (
	"fmt"
	"regexp"
)

// Two installs on one Docker engine number their tasks alike (1, 2, 3, ...).
// With the same owner label and container names, a starting runner adopts the
// other install's containers, removes its egress proxies, and its panel then
// deletes the workers of tasks it does not know. An instance name gives each
// install its own label value and names.

var instanceRE = regexp.MustCompile(`^[a-z][a-z0-9]{0,31}$`)

// ValidateInstance accepts an empty instance or a short lowercase name. A
// rejected name stops the runner: running without it would share the labels.
func ValidateInstance(name string) error {
	if name == "" || instanceRE.MatchString(name) {
		return nil
	}
	return fmt.Errorf("invalid %s=%q: use 1 to 32 lowercase letters and digits, starting with a letter", EnvSandboxInstance, name)
}

// managedBy is the LabelManagedBy value of this install's containers and networks.
func (b *DockerBackend) managedBy() string {
	if b.cfg.Instance == "" {
		return ManagedByRunner
	}
	return ManagedByRunner + "-" + b.cfg.Instance
}

// containerName builds the Docker name of a task's container.
func (b *DockerBackend) containerName(prefix, taskID string) string {
	if b.cfg.Instance == "" {
		return prefix + taskID
	}
	return prefix + b.cfg.Instance + "-" + taskID
}

func (b *DockerBackend) mcpContainerName(taskID, name string) string {
	if b.cfg.Instance != "" {
		taskID = b.cfg.Instance + "/" + taskID // no task ID holds a slash
	}
	return mcpContainerName(taskID, name)
}
