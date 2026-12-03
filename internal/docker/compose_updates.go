package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const (
	composeEnvironmentFileLabel = "com.docker.compose.project.environment_file"

	composeUpdateStatusCurrent   = "current"
	composeUpdateStatusAvailable = "available"
	composeUpdateStatusPending   = "pending"
	composeUpdateStatusUnknown   = "unknown"
	composeUpdateStatusPinned    = "pinned"
	composeUpdateStatusBuild     = "build"
)

var (
	composeUpdateServiceRegexp = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)

	ErrComposeUpdateStale = errors.New("compose update target changed")
)

type ComposeServiceUpdate struct {
	Service string `json:"service"`
	Image   string `json:"image"`
	Status  string `json:"status"`
}

type composeUpdateTarget struct {
	ID               string
	Project          string
	Service          string
	ProjectDir       string
	ConfigFiles      []string
	EnvironmentFiles []string
}

type composeRenderedConfig struct {
	Services map[string]composeRenderedService `json:"services"`
}

type composeRenderedService struct {
	Image    string          `json:"image"`
	Build    json.RawMessage `json:"build"`
	Platform string          `json:"platform"`
}

type composeLocalImage struct {
	ID           string
	RepoDigests  []string
	Architecture string
	OS           string
	Variant      string
}

type composeImagePlatform struct {
	OS           string
	Architecture string
	Variant      string
}

type composeDeployedServices map[string][]string

func (s *Service) CheckComposeUpdates(ctx context.Context, containerID string) ([]ComposeServiceUpdate, error) {
	updates := make([]ComposeServiceUpdate, 0)
	target, err := s.composeUpdateTarget(ctx, containerID)
	if err != nil {
		return updates, MapError(err)
	}
	deployed, err := s.composeUpdateDeployments(ctx, target)
	if err != nil {
		return updates, MapError(err)
	}
	config, err := s.composeUpdateConfigForServices(ctx, target, deployed)
	if err != nil {
		return updates, MapError(err)
	}

	services := make([]string, 0, len(config.Services))
	for service := range config.Services {
		if _, ok := deployed[service]; ok {
			services = append(services, service)
		}
	}
	sort.Strings(services)
	for _, service := range services {
		spec := config.Services[service]
		status, statusErr := s.composeUpdateServiceStatus(ctx, spec, deployed[service])
		if statusErr != nil {
			return updates, MapError(statusErr)
		}
		updates = append(updates, ComposeServiceUpdate{
			Service: service,
			Image:   normalizeComposeImageReference(spec.Image),
			Status:  status,
		})
	}
	return updates, nil
}

func (s *Service) ApplyComposeUpdate(
	ctx context.Context, containerID, service, expectedImage string,
) error {
	if !composeUpdateServiceRegexp.MatchString(service) {
		return MapError(ErrInvalidAction)
	}
	expectedImage = normalizeComposeImageReference(expectedImage)
	if expectedImage == "" {
		return MapError(ErrComposeUpdateStale)
	}

	target, err := s.composeUpdateTarget(ctx, containerID)
	if err != nil {
		return MapError(err)
	}
	deployed, err := s.composeUpdateDeployments(ctx, target)
	if err != nil {
		return MapError(err)
	}
	config, err := s.composeUpdateConfigForServices(ctx, target, deployed, service)
	if err != nil {
		return MapError(err)
	}
	spec, ok := config.Services[service]
	if !ok || normalizeComposeImageReference(spec.Image) != expectedImage {
		return MapError(ErrComposeUpdateStale)
	}
	deployedIDs, ok := deployed[service]
	if !ok {
		return MapError(ErrComposeUpdateStale)
	}
	status, err := s.composeUpdateServiceStatus(ctx, spec, deployedIDs)
	if err != nil {
		return MapError(err)
	}

	prefix := composeUpdateProjectArgs(target)
	switch status {
	case composeUpdateStatusCurrent:
		return nil
	case composeUpdateStatusPending:
		_, err = s.execute(ctx, composeUpdateUpCommand(prefix, service))
	case composeUpdateStatusAvailable:
		_, err = s.execute(ctx, composeUpdatePullCommand(prefix, service))
		if err == nil {

			freshTarget, targetErr := s.composeUpdateTarget(ctx, containerID)
			if targetErr != nil {
				err = targetErr
			} else if !sameComposeUpdateIdentity(target, freshTarget) {
				err = ErrComposeUpdateStale
			} else if err = s.recheckComposeUpdate(ctx, freshTarget, service, spec); err == nil {
				_, err = s.execute(ctx, composeUpdateUpCommand(prefix, service))
			}
		}
	default:
		return MapError(ErrComposeUpdateStale)
	}
	if err != nil {
		return MapError(err)
	}
	return nil
}

func (s *Service) recheckComposeUpdate(
	ctx context.Context, target composeUpdateTarget, service string, previous composeRenderedService,
) error {
	deployed, err := s.composeUpdateDeployments(ctx, target)
	if err != nil {
		return err
	}
	if !hasCompleteComposeDeployment(deployed[service]) {
		return ErrComposeUpdateStale
	}
	config, err := s.composeUpdateConfigForServices(ctx, target, deployed, service)
	if err != nil {
		return err
	}
	fresh, exists := config.Services[service]
	if !exists || composeBuildPresent(fresh.Build) || fresh.Platform != previous.Platform ||
		normalizeComposeImageReference(fresh.Image) != normalizeComposeImageReference(previous.Image) {
		return ErrComposeUpdateStale
	}
	return nil
}

func (s *Service) composeUpdateTarget(ctx context.Context, containerID string) (composeUpdateTarget, error) {
	if err := ValidateContainerID(containerID); err != nil {
		return composeUpdateTarget{}, err
	}
	args, err := dockerInspectLabelsCommand(containerID)
	if err != nil {
		return composeUpdateTarget{}, err
	}
	output, err := s.execute(ctx, args)
	if err != nil {
		return composeUpdateTarget{}, err
	}
	labels, err := parseContainerLabels(output)
	if err != nil {
		return composeUpdateTarget{}, err
	}
	return composeUpdateTargetFromLabels(containerID, labels)
}

func composeUpdateTargetFromLabels(containerID string, labels map[string]string) (composeUpdateTarget, error) {
	if err := ValidateContainerID(containerID); err != nil {
		return composeUpdateTarget{}, err
	}
	project := strings.TrimSpace(labels[composeProjectLabel])
	projectDir := strings.TrimSpace(labels[composeWorkingDirLabel])
	service := strings.TrimSpace(labels[composeServiceLabel])
	if !composeProjectNameRegexp.MatchString(project) ||
		!composeUpdateServiceRegexp.MatchString(service) ||
		!isAbsoluteComposePath(projectDir) {
		return composeUpdateTarget{}, ErrNotComposeProject
	}
	configFiles, ok := parseAbsoluteComposeLabelPaths(labels[composeConfigFilesLabel])
	if !ok || len(configFiles) == 0 {
		return composeUpdateTarget{}, ErrNotComposeProject
	}
	environmentFiles, ok := parseAbsoluteComposeLabelPaths(labels[composeEnvironmentFileLabel])
	if !ok {
		return composeUpdateTarget{}, ErrNotComposeProject
	}
	return composeUpdateTarget{
		ID:               containerID,
		Project:          project,
		Service:          service,
		ProjectDir:       projectDir,
		ConfigFiles:      configFiles,
		EnvironmentFiles: environmentFiles,
	}, nil
}

func parseAbsoluteComposeLabelPaths(value string) ([]string, bool) {
	if strings.TrimSpace(value) == "" {
		return []string{}, true
	}
	parts := strings.Split(value, ",")
	paths := make([]string, 0, len(parts))
	for _, part := range parts {
		path := strings.TrimSpace(part)
		if !isAbsoluteComposePath(path) {
			return nil, false
		}
		paths = append(paths, path)
	}
	return paths, true
}

func isAbsoluteComposePath(value string) bool {
	return strings.HasPrefix(value, "/") && !strings.ContainsAny(value, "\x00\r\n")
}

func (s *Service) composeUpdateConfigForServices(
	ctx context.Context, target composeUpdateTarget, deployed composeDeployedServices, extraServices ...string,
) (composeRenderedConfig, error) {
	config, err := s.composeUpdateConfig(ctx, target, false)
	if err != nil {
		return composeRenderedConfig{}, err
	}
	needsProfiles := false
	for service := range deployed {
		if _, ok := config.Services[service]; !ok {
			needsProfiles = true
			break
		}
	}
	if !needsProfiles {
		for _, service := range extraServices {
			if _, ok := config.Services[service]; !ok {
				needsProfiles = true
				break
			}
		}
	}
	if !needsProfiles {
		return config, nil
	}
	return s.composeUpdateConfig(ctx, target, true)
}

func (s *Service) composeUpdateConfig(
	ctx context.Context, target composeUpdateTarget, allProfiles bool,
) (composeRenderedConfig, error) {
	args := composeUpdateConfigCommand(target, allProfiles)
	output, err := s.execute(ctx, args)
	if err != nil {
		return composeRenderedConfig{}, err
	}
	var config composeRenderedConfig
	if err := json.Unmarshal(output, &config); err != nil || config.Services == nil {
		return composeRenderedConfig{}, errInvalidOutput
	}
	return config, nil
}

func (s *Service) composeUpdateDeployments(ctx context.Context, target composeUpdateTarget) (composeDeployedServices, error) {
	containers, err := s.Containers(ctx)
	if err != nil {
		return nil, err
	}
	deployed := make(composeDeployedServices)
	for _, container := range containers {
		if container.Project != target.Project || !composeUpdateServiceRegexp.MatchString(container.Service) {
			continue
		}
		if err := ValidateContainerID(container.ID); err != nil {
			deployed[container.Service] = append(deployed[container.Service], "")
			continue
		}

		labels, labelErr := s.composeUpdateContainerLabels(ctx, container.ID)
		if labelErr != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			deployed[container.Service] = append(deployed[container.Service], "")
			continue
		}
		if isComposeOneOff(labels) {
			continue
		}
		candidate, targetErr := composeUpdateTargetFromLabels(container.ID, labels)
		if targetErr != nil || !sameComposeUpdateIdentity(target, candidate) || candidate.Service != container.Service {

			deployed[container.Service] = append(deployed[container.Service], "")
			continue
		}

		imageID, imageErr := s.composeUpdateDeployedImageID(ctx, container.ID)
		if imageErr != nil {

			deployed[container.Service] = append(deployed[container.Service], "")
			continue
		}
		deployed[container.Service] = append(deployed[container.Service], imageID)
	}
	return deployed, nil
}

func (s *Service) composeUpdateContainerLabels(ctx context.Context, containerID string) (map[string]string, error) {
	args, err := dockerInspectLabelsCommand(containerID)
	if err != nil {
		return nil, err
	}
	output, err := s.execute(ctx, args)
	if err != nil {
		return nil, err
	}
	return parseContainerLabels(output)
}

func (s *Service) composeUpdateDeployedImageID(ctx context.Context, containerID string) (string, error) {
	args, err := dockerInUseInspectCommand([]string{containerID})
	if err != nil {
		return "", err
	}
	output, err := s.execute(ctx, args)
	if err != nil {
		return "", err
	}
	for _, line := range splitDockerLines(output) {
		imageRef, _, ok := splitInUseLine(line)
		if ok {
			return normalizeImageID(imageRef), nil
		}
	}
	return "", errInvalidOutput
}

func sameComposeUpdateIdentity(left, right composeUpdateTarget) bool {
	return left.Project == right.Project && left.ProjectDir == right.ProjectDir &&
		slices.Equal(left.ConfigFiles, right.ConfigFiles) &&
		slices.Equal(left.EnvironmentFiles, right.EnvironmentFiles)
}

func hasCompleteComposeDeployment(imageIDs []string) bool {
	return len(imageIDs) > 0 && !slices.Contains(imageIDs, "")
}

func isComposeOneOff(labels map[string]string) bool {
	value := strings.TrimSpace(labels["com.docker.compose.oneoff"])
	return strings.EqualFold(value, "true") || value == "1"
}

func (s *Service) composeUpdateServiceStatus(
	ctx context.Context, spec composeRenderedService, deployedIDs []string,
) (string, error) {
	if composeBuildPresent(spec.Build) {
		return composeUpdateStatusBuild, nil
	}
	image := normalizeComposeImageReference(spec.Image)
	if image == "" {
		return composeUpdateStatusUnknown, nil
	}
	if isPinnedComposeImage(image) {
		return composeUpdateStatusPinned, nil
	}
	if !hasCompleteComposeDeployment(deployedIDs) {
		return composeUpdateStatusUnknown, nil
	}

	localArgs, err := dockerImageInspectCommand(image)
	if err != nil {
		return composeUpdateStatusUnknown, nil
	}
	localOutput, err := s.execute(ctx, localArgs)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return composeUpdateStatusUnknown, nil
	}
	local, err := parseComposeLocalImage(localOutput)
	if err != nil || local.ID == "" {
		return composeUpdateStatusUnknown, nil
	}
	localDigests, hasRepositoryDigest := composeLocalRepositoryDigests(local.RepoDigests, image)
	if !hasRepositoryDigest {
		return composeUpdateStatusUnknown, nil
	}

	registryDigests, registryErr := s.composeUpdateRegistryDigests(ctx, image, spec, local)
	if registryErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return composeUpdateStatusUnknown, nil
	}
	if len(registryDigests) == 0 {
		return composeUpdateStatusUnknown, nil
	}
	localMatchesRegistry := false
	for _, digest := range registryDigests {
		if localDigests[digest] {
			localMatchesRegistry = true
			break
		}
	}
	if !localMatchesRegistry {
		return composeUpdateStatusAvailable, nil
	}

	localID := normalizeImageID(local.ID)
	deployedMatchesLocal := true
	for _, deployedID := range deployedIDs {
		if normalizeImageID(deployedID) != localID {
			deployedMatchesLocal = false
			break
		}
	}
	if deployedMatchesLocal {
		return composeUpdateStatusCurrent, nil
	}
	return composeUpdateStatusPending, nil
}

func composeBuildPresent(raw json.RawMessage) bool {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || bytes.Equal(value, []byte("null")) || bytes.Equal(value, []byte(`""`)) {
		return false
	}
	return true
}

func normalizeComposeImageReference(image string) string {
	image = strings.TrimSpace(image)
	if image == "" || strings.Contains(image, "@") {
		return image
	}
	lastSlash := strings.LastIndexByte(image, '/')
	lastPart := image[lastSlash+1:]

	if strings.Contains(lastPart, ":") {
		return image
	}
	return image + ":latest"
}

func isPinnedComposeImage(image string) bool {
	index := strings.LastIndexByte(image, '@')
	if index <= 0 || index+1 >= len(image) {
		return false
	}
	return strings.HasPrefix(strings.ToLower(image[index+1:]), "sha256:")
}

func canonicalComposeRepository(reference string) string {
	reference = strings.TrimSpace(reference)
	if at := strings.LastIndexByte(reference, '@'); at >= 0 {
		reference = reference[:at]
	}
	lastSlash := strings.LastIndexByte(reference, '/')
	lastPartStart := lastSlash + 1
	if colon := strings.LastIndexByte(reference[lastPartStart:], ':'); colon >= 0 {
		reference = reference[:lastPartStart+colon]
	}
	if reference == "" {
		return ""
	}
	parts := strings.Split(reference, "/")
	first := parts[0]
	isRegistry := strings.Contains(first, ".") || strings.Contains(first, ":") || first == "localhost"
	if !isRegistry {
		if len(parts) == 1 {
			parts = append([]string{"docker.io", "library"}, parts...)
		} else {
			parts = append([]string{"docker.io"}, parts...)
		}
	} else {
		if first == "index.docker.io" || first == "registry-1.docker.io" {
			parts[0] = "docker.io"
		}
		if parts[0] == "docker.io" && len(parts) == 2 {
			parts = append([]string{"docker.io", "library"}, parts[1:]...)
		}
	}
	return strings.Join(parts, "/")
}

func composeLocalRepositoryDigests(repoDigests []string, imageReference string) (map[string]bool, bool) {
	expectedRepository := canonicalComposeRepository(imageReference)
	digests := make(map[string]bool)
	hasRepository := false
	for _, repoDigest := range repoDigests {
		index := strings.LastIndexByte(repoDigest, '@')
		if index < 0 || canonicalComposeRepository(repoDigest[:index]) != expectedRepository {
			continue
		}
		digest := strings.TrimSpace(repoDigest[index+1:])
		if !imageDigestRefRegexp.MatchString(digest) {
			continue
		}
		hasRepository = true
		digests[digest] = true
	}
	return digests, hasRepository
}

func parseComposeLocalImage(data []byte) (composeLocalImage, error) {
	var items []struct {
		ID           string   `json:"Id"`
		RepoDigests  []string `json:"RepoDigests"`
		Architecture string   `json:"Architecture"`
		OS           string   `json:"Os"`
		Variant      string   `json:"Variant"`
	}
	if err := json.Unmarshal(data, &items); err != nil || len(items) == 0 {
		return composeLocalImage{}, errInvalidOutput
	}
	item := items[0]
	return composeLocalImage{
		ID:           item.ID,
		RepoDigests:  item.RepoDigests,
		Architecture: item.Architecture,
		OS:           item.OS,
		Variant:      item.Variant,
	}, nil
}

func (s *Service) composeUpdateRegistryDigests(
	ctx context.Context, image string, spec composeRenderedService, local composeLocalImage,
) ([]string, error) {
	if err := ValidateImageRef(image); err != nil {
		return nil, err
	}
	output, err := s.execute(ctx, composeUpdateRegistryInspectCommand(image))
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Digest    string `json:"digest"`
		MediaType string `json:"mediaType"`
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
				Variant      string `json:"variant"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	trimmed := bytes.TrimSpace(output)
	if len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(trimmed, &manifest) != nil {
		return nil, errInvalidOutput
	}
	mediaType := strings.ToLower(manifest.MediaType)
	digests := make([]string, 0, len(manifest.Manifests)+1)
	if imageDigestRefRegexp.MatchString(manifest.Digest) {
		digests = append(digests, manifest.Digest)
	}
	if len(manifest.Manifests) == 0 {
		if len(digests) == 0 && (strings.Contains(mediaType, "index") || strings.Contains(mediaType, "manifest.list")) {
			return nil, nil
		}
		return uniqueComposeDigests(digests), nil
	}

	wanted := composeImagePlatformFromService(spec.Platform)
	if wanted.OS == "" || wanted.Architecture == "" {
		wanted = composeImagePlatform{OS: local.OS, Architecture: local.Architecture, Variant: local.Variant}
	}
	selected := make([]string, 0, 1)
	for _, candidate := range manifest.Manifests {
		if !imageDigestRefRegexp.MatchString(candidate.Digest) ||
			!composePlatformMatches(wanted, composeImagePlatform{
				OS: candidate.Platform.OS, Architecture: candidate.Platform.Architecture, Variant: candidate.Platform.Variant,
			}) {
			continue
		}
		selected = append(selected, candidate.Digest)
	}
	if len(selected) == 1 {
		digests = append(digests, selected[0])
	}
	return uniqueComposeDigests(digests), nil
}

func composeImagePlatformFromService(value string) composeImagePlatform {
	parts := strings.Split(strings.TrimSpace(value), "/")
	if len(parts) < 2 || len(parts) > 3 {
		return composeImagePlatform{}
	}
	platform := composeImagePlatform{OS: parts[0], Architecture: parts[1]}
	if len(parts) == 3 {
		platform.Variant = parts[2]
	}
	return platform
}

func composePlatformMatches(wanted, candidate composeImagePlatform) bool {
	if wanted.OS == "" || wanted.Architecture == "" || candidate.OS == "" || candidate.Architecture == "" ||
		!strings.EqualFold(wanted.OS, candidate.OS) || !strings.EqualFold(wanted.Architecture, candidate.Architecture) {
		return false
	}
	if wanted.Variant != "" {
		return strings.EqualFold(wanted.Variant, candidate.Variant)
	}
	return true
}

func uniqueComposeDigests(digests []string) []string {
	seen := make(map[string]struct{}, len(digests))
	unique := make([]string, 0, len(digests))
	for _, digest := range digests {
		if _, ok := seen[digest]; ok {
			continue
		}
		seen[digest] = struct{}{}
		unique = append(unique, digest)
	}
	return unique
}

func composeUpdateProjectArgs(target composeUpdateTarget) []string {
	args := []string{"compose", "--project-directory", target.ProjectDir, "-p", target.Project}
	for _, file := range target.ConfigFiles {
		args = append(args, "-f", file)
	}
	for _, file := range target.EnvironmentFiles {
		args = append(args, "--env-file", file)
	}
	return args
}

func composeUpdateConfigCommand(target composeUpdateTarget, allProfiles bool) []string {
	args := composeUpdateProjectArgs(target)
	if allProfiles {
		args = append(args, "--profile", "*")
	}
	return append(args, "config", "--format", "json")
}

func composeUpdateRegistryInspectCommand(image string) []string {
	return []string{"buildx", "imagetools", "inspect", "--format", `{{json .Manifest}}`, image}
}

func composeUpdatePullCommand(prefix []string, service string) []string {
	args := append([]string(nil), prefix...)
	return append(args, "pull", "--policy", "always", service)
}

func composeUpdateUpCommand(prefix []string, service string) []string {
	args := append([]string(nil), prefix...)
	return append(args, "up", "-d", "--no-deps", "--no-build", "--pull", "never", service)
}
