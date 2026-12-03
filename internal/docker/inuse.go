package docker

import (
	"context"

	"changeme/internal/model"
)

type inUseIndex struct {
	volumes map[string]struct{}
}

func emptyInUseIndex() inUseIndex {
	return inUseIndex{volumes: make(map[string]struct{})}
}

func emptyInUseSummary() inUseSummary {
	return inUseSummary{
		volumeContainerIDs: make([]string, 0, 8),
		imageRefs:          make(map[string]struct{}, 8),
		networks:           make(map[string]struct{}, 8),
	}
}

func (s *Service) containerInUseRefs(ctx context.Context) (inUseSummary, error) {
	output, err := s.execute(ctx, dockerInUseSummaryCommand())
	if err != nil {
		return emptyInUseSummary(), inUseFailure(ctx)
	}
	return parseInUseSummary(output), nil
}

func (s *Service) containerInUseIndex(ctx context.Context) (inUseIndex, error) {
	summary, err := s.containerInUseRefs(ctx)
	if err != nil {
		return emptyInUseIndex(), err
	}
	index := emptyInUseIndex()
	containerIDs := summary.volumeContainerIDs
	if len(containerIDs) == 0 {

		return index, nil
	}
	for start := 0; start < len(containerIDs); start += inUseInspectBatchSize {
		end := start + inUseInspectBatchSize
		if end > len(containerIDs) {
			end = len(containerIDs)
		}
		args, err := dockerInUseInspectCommand(containerIDs[start:end])
		if err != nil {

			return emptyInUseIndex(), inUseFailure(ctx)
		}
		batchOutput, err := s.execute(ctx, args)
		if err != nil {
			return emptyInUseIndex(), inUseFailure(ctx)
		}
		_, batchVolumes := parseInUseIndex(batchOutput)
		for name := range batchVolumes {
			index.volumes[name] = struct{}{}
		}
	}
	return index, nil
}

func emptyNetworkInUseIndex() map[string]struct{} {
	return make(map[string]struct{}, 8)
}

func (s *Service) containerNetworkInUseIndex(ctx context.Context) (map[string]struct{}, error) {
	summary, err := s.containerInUseRefs(ctx)
	if err != nil {
		return emptyNetworkInUseIndex(), err
	}
	if len(summary.networks) == 0 {
		return emptyNetworkInUseIndex(), nil
	}
	return summary.networks, nil
}

func inUseFailure(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func markImageInUse(images []model.DockerImage, summary inUseSummary) {
	for position := range images {
		id := normalizeImageID(images[position].ID)
		if id == "" {
			images[position].InUse = false
			continue
		}
		candidates := make([]string, 0, 4)
		candidates = append(candidates, id)
		if len(id) > 12 {
			candidates = append(candidates, id[:12])
		}
		if images[position].Repository != "" && images[position].Repository != "<none>" {
			if images[position].Tag != "" && images[position].Tag != "<none>" {
				candidates = append(candidates, images[position].Repository+":"+images[position].Tag)
			}
			candidates = append(candidates, images[position].Repository)
		}
		inUse := false
		for _, candidate := range candidates {
			if _, hit := summary.imageRefs[candidate]; hit {
				inUse = true
				break
			}
		}
		images[position].InUse = inUse
	}
}

func markVolumeInUse(volumes []model.DockerVolume, index inUseIndex) {
	for position := range volumes {
		_, inUse := index.volumes[volumes[position].Name]
		volumes[position].InUse = inUse
	}
}
