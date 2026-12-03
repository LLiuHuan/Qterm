package app

import (
	"context"
	"time"

	"changeme/internal/docker"
)

const (
	dockerComposeUpdateCheckTimeout = 90 * time.Second
	dockerComposeUpdateApplyTimeout = 13 * time.Minute
)

func (s *Service) DockerCheckComposeUpdates(
	ctx context.Context, sessionID, containerID string,
) ([]docker.ComposeServiceUpdate, error) {
	if err := s.requireDockerPanel(ctx, sessionID); err != nil {
		return nil, err
	}
	runner, err := s.dockerRunner(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, dockerComposeUpdateCheckTimeout)
	defer cancel()
	return publicValue(docker.NewService(runner).CheckComposeUpdates(callCtx, containerID))
}

func (s *Service) DockerApplyComposeUpdate(
	ctx context.Context, sessionID, containerID, service, expectedImage string,
) error {
	if err := s.requireDockerPanel(ctx, sessionID); err != nil {
		return err
	}
	runner, err := s.dockerRunner(ctx, sessionID)
	if err != nil {
		return err
	}
	callCtx, cancel := context.WithTimeout(ctx, dockerComposeUpdateApplyTimeout)
	defer cancel()
	return publicError(docker.NewService(runner).ApplyComposeUpdate(callCtx, containerID, service, expectedImage))
}
