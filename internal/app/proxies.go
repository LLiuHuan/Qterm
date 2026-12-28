package app

import (
	"changeme/internal/errno"
	"changeme/internal/model"
)

func (s *Service) ListProxies() ([]model.ProxyRecord, error) {
	if s == nil || s.proxies == nil {
		return nil, errno.New(errno.CodeSessionClosed, "proxy.not_ready", "")
	}
	return publicValue(s.proxies.ListProxies())
}

func (s *Service) CreateProxy(input model.ProxyInput) (model.ProxyRecord, error) {
	if s == nil || s.proxies == nil {
		return model.ProxyRecord{}, errno.New(errno.CodeSessionClosed, "proxy.not_ready", "")
	}
	record, err := s.proxies.CreateProxy(input)
	if err != nil {
		return model.ProxyRecord{}, publicError(err)
	}
	s.markBackupDirty()
	return record, nil
}

func (s *Service) UpdateProxy(id string, input model.ProxyInput) (model.ProxyRecord, error) {
	if s == nil || s.proxies == nil {
		return model.ProxyRecord{}, errno.New(errno.CodeSessionClosed, "proxy.not_ready", "")
	}
	record, err := s.proxies.UpdateProxy(id, input)
	if err != nil {
		return model.ProxyRecord{}, publicError(err)
	}
	s.markBackupDirty()
	return record, nil
}

func (s *Service) DeleteProxy(id string) (int, error) {
	if s == nil || s.proxies == nil {
		return 0, errno.New(errno.CodeSessionClosed, "proxy.not_ready", "")
	}
	detached, err := s.proxies.DeleteProxy(id)
	if err != nil {
		return 0, publicError(err)
	}
	s.markBackupDirty()
	return detached, nil
}
