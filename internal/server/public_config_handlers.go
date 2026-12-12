package server

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"

	p2pstreamv1 "p2pstream/gen/proto/p2pstream/v1"
	"p2pstream/internal/db"
)

func (a *App) GetPublicProxyConfig(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.GetPublicProxyConfigRequest],
) (*connect.Response[p2pstreamv1.GetPublicProxyConfigResponse], error) {
	if _, err := a.requireUser(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().getPublicProxyConfig(ctx, req)
}

func (s *publicConfigService) getPublicProxyConfig(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.GetPublicProxyConfigRequest],
) (*connect.Response[p2pstreamv1.GetPublicProxyConfigResponse], error) {
	a := s.app
	resp, err := a.publicProxyConfigResponse(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(resp), nil
}

func (a *App) ListPublicRouteTargetHealthTraces(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.ListPublicRouteTargetHealthTracesRequest],
) (*connect.Response[p2pstreamv1.ListPublicRouteTargetHealthTracesResponse], error) {
	if _, err := a.requireUser(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().listPublicRouteTargetHealthTraces(ctx, req)
}

func (s *publicConfigService) listPublicRouteTargetHealthTraces(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.ListPublicRouteTargetHealthTracesRequest],
) (*connect.Response[p2pstreamv1.ListPublicRouteTargetHealthTracesResponse], error) {
	if req.Msg.RouteTargetId <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("route target id is required"))
	}
	limit := req.Msg.Limit
	if limit <= 0 || limit > publicRouteTargetHealthTraceLimitPerTarget {
		limit = publicRouteTargetHealthTraceLimitPerTarget
	}
	var traces []*p2pstreamv1.PublicRouteTargetHealthTrace
	var retained int64
	if s.targetHealth != nil {
		traces, retained = s.targetHealth.listHealthTraces(req.Msg.RouteTargetId, req.Msg.AgentId, limit, req.Msg.FailuresOnly)
	}
	return connect.NewResponse(&p2pstreamv1.ListPublicRouteTargetHealthTracesResponse{
		Traces:               traces,
		RetainedCount:        retained,
		MaxRetainedPerTarget: publicRouteTargetHealthTraceLimitPerTarget,
	}), nil
}

func (a *App) CreatePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.CreatePublicListenerRequest],
) (*connect.Response[p2pstreamv1.CreatePublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().createPublicListener(ctx, req)
}

func (s *publicConfigService) createPublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.CreatePublicListenerRequest],
) (*connect.Response[p2pstreamv1.CreatePublicListenerResponse], error) {
	a := s.app
	params, err := a.validatePublicListenerInput(req.Msg.Name, req.Msg.BindAddress, req.Msg.Port, req.Msg.Protocol, req.Msg.Enabled, false)
	if err != nil {
		return nil, err
	}
	if err := a.ensurePublicConfigCandidatePrerequisites(ctx); err != nil {
		return nil, err
	}
	var listener db.PublicListener
	err = func() error {
		a.publicConfigRefreshMu.Lock()
		defer a.publicConfigRefreshMu.Unlock()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		q := s.db.Queries.WithTx(tx)
		listener, err = q.CreatePublicListener(ctx, db.CreatePublicListenerParams{
			Name: params.Name, BindAddress: params.BindAddress, Port: params.Port,
			Protocol: params.Protocol, Enabled: params.Enabled,
		})
		if err != nil {
			return err
		}
		if err := q.MarkPublicListenerSiteMigrated(ctx, listener.ID); err != nil {
			return err
		}
		rows, snapshot, err := preparePublicConfigCandidateTx(ctx, q)
		if err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		a.applyPreparedPublicConfigCandidate(rows, snapshot)
		return nil
	}()
	if err != nil {
		return nil, publicDBError(err)
	}
	status, err := a.reconcilePublicListenerAfterPreparedMutation(ctx, listener.ID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.CreatePublicListenerResponse{
		Listener: publicListenerToProto(listener),
		Status:   status,
		Proxy:    publicConfigProxyStatus(s.runtime),
	}), nil
}

func (a *App) UpdatePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.UpdatePublicListenerRequest],
) (*connect.Response[p2pstreamv1.UpdatePublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().updatePublicListener(ctx, req)
}

func (s *publicConfigService) updatePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.UpdatePublicListenerRequest],
) (*connect.Response[p2pstreamv1.UpdatePublicListenerResponse], error) {
	a := s.app
	params, err := a.validatePublicListenerInput(req.Msg.Name, req.Msg.BindAddress, req.Msg.Port, req.Msg.Protocol, req.Msg.Enabled, false)
	if err != nil {
		return nil, err
	}
	params.ID = req.Msg.Id
	if err := a.ensurePublicConfigCandidatePrerequisites(ctx); err != nil {
		return nil, err
	}
	var listener db.PublicListener
	err = func() error {
		a.publicConfigRefreshMu.Lock()
		defer a.publicConfigRefreshMu.Unlock()
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		q := s.db.Queries.WithTx(tx)
		existing, err := q.GetPublicListener(ctx, req.Msg.Id)
		if err != nil {
			return err
		}
		listener, err = q.UpdatePublicListener(ctx, params)
		if err != nil {
			return err
		}
		if existing.Protocol != listener.Protocol {
			if err := validatePublishedSitesForListenerProtocolChangeTx(ctx, q, listener.ID); err != nil {
				return err
			}
		}
		rows, snapshot, err := preparePublicConfigCandidateTx(ctx, q)
		if err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		a.applyPreparedPublicConfigCandidate(rows, snapshot)
		return nil
	}()
	if err != nil {
		if connect.CodeOf(err) != connect.CodeUnknown {
			return nil, err
		}
		return nil, publicDBError(err)
	}
	status, err := a.reconcilePublicListenerAfterPreparedMutation(ctx, listener.ID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.UpdatePublicListenerResponse{
		Listener: publicListenerToProto(listener),
		Status:   status,
		Proxy:    publicConfigProxyStatus(s.runtime),
	}), nil
}

func (a *App) DeletePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DeletePublicListenerRequest],
) (*connect.Response[p2pstreamv1.DeletePublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().deletePublicListener(ctx, req)
}

func (s *publicConfigService) deletePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DeletePublicListenerRequest],
) (*connect.Response[p2pstreamv1.DeletePublicListenerResponse], error) {
	a := s.app
	a.publicListenerLifecycleMu.Lock()
	defer a.publicListenerLifecycleMu.Unlock()
	a.publicConfigRefreshMu.Lock()
	defer a.publicConfigRefreshMu.Unlock()
	a.proxyMu.Lock()
	busy := false
	if runtime := a.publicListenerState[req.Msg.Id]; runtime != nil {
		busy = runtime.Server != nil || runtime.State == p2pstreamv1.ProxyState_PROXY_STATE_STARTING || runtime.State == p2pstreamv1.ProxyState_PROXY_STATE_STOPPING || runtime.State == p2pstreamv1.ProxyState_PROXY_STATE_RUNNING
	}
	a.proxyMu.Unlock()
	if busy {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("stop or disable listener before deleting it"))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, publicDBError(err)
	}
	defer tx.Rollback()
	q := s.db.Queries.WithTx(tx)
	if _, err := q.GetPublicListener(ctx, req.Msg.Id); err != nil {
		return nil, publicDBError(err)
	}
	if err := q.DeletePublicListener(ctx, req.Msg.Id); err != nil {
		return nil, publicDBError(err)
	}
	rows, snapshot, err := preparePublicConfigCandidateTx(ctx, q)
	if err != nil {
		return nil, publicDBError(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, publicDBError(err)
	}
	a.applyPreparedPublicConfigCandidate(rows, snapshot)
	return connect.NewResponse(&p2pstreamv1.DeletePublicListenerResponse{}), nil
}

func (a *App) EnablePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.EnablePublicListenerRequest],
) (*connect.Response[p2pstreamv1.EnablePublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().enablePublicListener(ctx, req)
}

func (s *publicConfigService) enablePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.EnablePublicListenerRequest],
) (*connect.Response[p2pstreamv1.EnablePublicListenerResponse], error) {
	a := s.app
	listener, err := s.db.GetPublicListener(ctx, req.Msg.Id)
	if err != nil {
		return nil, publicDBError(err)
	}
	if _, err := a.validatePublicListenerInput(listener.Name, listener.BindAddress, listener.Port, protoProtocolFromString(listener.Protocol), true, true); err != nil {
		return nil, err
	}
	listener, err = s.db.SetPublicListenerEnabled(ctx, db.SetPublicListenerEnabledParams{ID: req.Msg.Id, Enabled: 1})
	if err != nil {
		return nil, publicDBError(err)
	}
	status, err := a.reconcilePublicListenerAfterMutation(ctx, listener.ID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.EnablePublicListenerResponse{
		Listener: publicListenerToProto(listener),
		Status:   status,
		Proxy:    publicConfigProxyStatus(s.runtime),
	}), nil
}

func (a *App) DisablePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DisablePublicListenerRequest],
) (*connect.Response[p2pstreamv1.DisablePublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().disablePublicListener(ctx, req)
}

func (s *publicConfigService) disablePublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DisablePublicListenerRequest],
) (*connect.Response[p2pstreamv1.DisablePublicListenerResponse], error) {
	a := s.app
	a.publicListenerLifecycleMu.Lock()
	defer a.publicListenerLifecycleMu.Unlock()
	listener, err := s.db.SetPublicListenerEnabled(ctx, db.SetPublicListenerEnabledParams{ID: req.Msg.Id, Enabled: 0})
	if err != nil {
		return nil, publicDBError(err)
	}
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	status, err := a.stopPublicListenerRuntime(ctx, listener.ID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.DisablePublicListenerResponse{
		Listener: publicListenerToProto(listener),
		Status:   status,
		Proxy:    publicConfigProxyStatus(s.runtime),
	}), nil
}

func (a *App) StartPublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.StartPublicListenerRequest],
) (*connect.Response[p2pstreamv1.StartPublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().startPublicListener(ctx, req)
}

func (s *publicConfigService) startPublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.StartPublicListenerRequest],
) (*connect.Response[p2pstreamv1.StartPublicListenerResponse], error) {
	a := s.app
	a.publicListenerLifecycleMu.Lock()
	defer a.publicListenerLifecycleMu.Unlock()
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	status, err := a.startPublicListenerRuntime(ctx, req.Msg.Id, true)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.StartPublicListenerResponse{Status: status, Proxy: publicConfigProxyStatus(s.runtime)}), nil
}

func (a *App) StopPublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.StopPublicListenerRequest],
) (*connect.Response[p2pstreamv1.StopPublicListenerResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().stopPublicListener(ctx, req)
}

func (s *publicConfigService) stopPublicListener(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.StopPublicListenerRequest],
) (*connect.Response[p2pstreamv1.StopPublicListenerResponse], error) {
	a := s.app
	a.publicListenerLifecycleMu.Lock()
	defer a.publicListenerLifecycleMu.Unlock()
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	status, err := a.stopPublicListenerRuntime(ctx, req.Msg.Id)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.StopPublicListenerResponse{Status: status, Proxy: publicConfigProxyStatus(s.runtime)}), nil
}

func (a *App) CreatePublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.CreatePublicRouteRequest],
) (*connect.Response[p2pstreamv1.CreatePublicRouteResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().createPublicRoute(ctx, req)
}

func (s *publicConfigService) createPublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.CreatePublicRouteRequest],
) (*connect.Response[p2pstreamv1.CreatePublicRouteResponse], error) {
	a := s.app
	if req.Msg.SiteId != nil && *req.Msg.SiteId < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("site ID cannot be negative"))
	}
	params, routeTargets, err := a.validatePublicRouteInput(
		ctx,
		req.Msg.ListenerId,
		optionalPublicSiteID(req.Msg.SiteId),
		req.Msg.Priority,
		req.Msg.HostPattern,
		req.Msg.PathPrefix,
		req.Msg.TargetLoadBalancing,
		req.Msg.IsDefault,
		req.Msg.Targets,
		req.Msg.Enabled,
		req.Msg.Action,
		req.Msg.RedirectTargetMode,
		req.Msg.RedirectTarget,
		req.Msg.RedirectStatusCode,
		req.Msg.RedirectPreservePathSuffix,
		req.Msg.RedirectPreserveQuery,
		req.Msg.PathSecurityMode,
		req.Msg.AccessPolicyId,
		existingPublicRouteTargetSecrets{},
	)
	if err != nil {
		return nil, err
	}
	route, storedTargets, err := a.createPublicRouteWithTargets(ctx, params, routeTargets)
	if err != nil {
		return nil, publicDBError(err)
	}
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	upstreamHeaders, responseHeaders := a.publicRouteTargetHeaderMaps(ctx)
	return connect.NewResponse(&p2pstreamv1.CreatePublicRouteResponse{Route: publicRouteToProto(route, storedTargets, upstreamHeaders, responseHeaders, s.targetHealth)}), nil
}

func (a *App) UpdatePublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.UpdatePublicRouteRequest],
) (*connect.Response[p2pstreamv1.UpdatePublicRouteResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().updatePublicRoute(ctx, req)
}

func (s *publicConfigService) updatePublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.UpdatePublicRouteRequest],
) (*connect.Response[p2pstreamv1.UpdatePublicRouteResponse], error) {
	a := s.app
	if req.Msg.SiteId != nil && *req.Msg.SiteId < 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("site ID cannot be negative"))
	}
	existingSecrets, err := a.existingPublicRouteTargetSecrets(ctx, req.Msg.Id)
	if err != nil {
		return nil, publicDBError(err)
	}
	existingRoute, err := s.db.GetPublicRoute(ctx, req.Msg.Id)
	if err != nil {
		return nil, publicDBError(err)
	}
	siteID := existingRoute.SiteID
	if req.Msg.SiteId != nil {
		siteID = optionalPublicSiteID(req.Msg.SiteId)
	}
	params, routeTargets, err := a.validatePublicRouteInput(
		ctx,
		req.Msg.ListenerId,
		siteID,
		req.Msg.Priority,
		req.Msg.HostPattern,
		req.Msg.PathPrefix,
		req.Msg.TargetLoadBalancing,
		req.Msg.IsDefault,
		req.Msg.Targets,
		req.Msg.Enabled,
		req.Msg.Action,
		req.Msg.RedirectTargetMode,
		req.Msg.RedirectTarget,
		req.Msg.RedirectStatusCode,
		req.Msg.RedirectPreservePathSuffix,
		req.Msg.RedirectPreserveQuery,
		req.Msg.PathSecurityMode,
		req.Msg.AccessPolicyId,
		existingSecrets,
	)
	if err != nil {
		return nil, err
	}
	params.ID = req.Msg.Id
	route, storedTargets, err := a.updatePublicRouteWithTargets(ctx, params, routeTargets)
	if err != nil {
		return nil, publicDBError(err)
	}
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	upstreamHeaders, responseHeaders := a.publicRouteTargetHeaderMaps(ctx)
	return connect.NewResponse(&p2pstreamv1.UpdatePublicRouteResponse{Route: publicRouteToProto(route, storedTargets, upstreamHeaders, responseHeaders, s.targetHealth)}), nil
}

func (a *App) existingPublicRouteTargetSecrets(ctx context.Context, routeID int64) (existingPublicRouteTargetSecrets, error) {
	targets, err := a.DB.ListPublicRouteTargetsByRoute(ctx, routeID)
	if err != nil {
		return existingPublicRouteTargetSecrets{}, err
	}
	secrets := existingPublicRouteTargetSecrets{
		DestinationPolicies: make(map[int64]string, len(targets)),
		UpstreamHeaders:     make(map[int64]existingSensitiveUpstreamHeaderValue),
		BasicAuthPasswords:  make(map[int64]string),
	}
	for _, target := range targets {
		secrets.DestinationPolicies[target.ID] = target.DestinationPolicyJson
		if target.UpstreamBasicAuthEnabled != 0 && target.UpstreamBasicAuthPassword != "" {
			secrets.BasicAuthPasswords[target.ID] = target.UpstreamBasicAuthPassword
		}
		headers, err := a.DB.ListPublicRouteTargetUpstreamHeadersByTarget(ctx, target.ID)
		if err != nil {
			return existingPublicRouteTargetSecrets{}, err
		}
		for _, header := range headers {
			if header.Sensitive == 0 && !isForcedSensitiveUpstreamHeader(header.Name) {
				continue
			}
			secrets.UpstreamHeaders[header.ID] = existingSensitiveUpstreamHeaderValue{
				TargetID: header.TargetID,
				Name:     header.Name,
				Value:    header.Value,
			}
		}
	}
	return secrets, nil
}

func (a *App) createPublicRouteWithTargets(
	ctx context.Context,
	params db.UpdatePublicRouteParams,
	targets []publicRouteTargetMutationInput,
) (db.PublicRoute, []db.PublicRouteTarget, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	defer tx.Rollback()

	qtx := a.DB.WithTx(tx)
	route, err := qtx.CreatePublicRoute(ctx, db.CreatePublicRouteParams{
		ListenerID:                 params.ListenerID,
		SiteID:                     params.SiteID,
		Priority:                   params.Priority,
		HostPattern:                params.HostPattern,
		PathPrefix:                 params.PathPrefix,
		TargetLoadBalancing:        params.TargetLoadBalancing,
		IsDefault:                  params.IsDefault,
		Action:                     params.Action,
		RedirectTargetMode:         params.RedirectTargetMode,
		RedirectTarget:             params.RedirectTarget,
		RedirectStatusCode:         params.RedirectStatusCode,
		RedirectPreservePathSuffix: params.RedirectPreservePathSuffix,
		RedirectPreserveQuery:      params.RedirectPreserveQuery,
		PathSecurityMode:           params.PathSecurityMode,
		AccessPolicyID:             params.AccessPolicyID,
		Enabled:                    params.Enabled,
	})
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	storedTargets, err := insertPublicRouteTargets(ctx, qtx, route.ID, targets)
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return db.PublicRoute{}, nil, err
	}
	return route, storedTargets, nil
}

func (a *App) updatePublicRouteWithTargets(
	ctx context.Context,
	params db.UpdatePublicRouteParams,
	targets []publicRouteTargetMutationInput,
) (db.PublicRoute, []db.PublicRouteTarget, error) {
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	defer tx.Rollback()

	qtx := a.DB.WithTx(tx)
	route, err := qtx.UpdatePublicRoute(ctx, params)
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	existingTargets, err := qtx.ListPublicRouteTargetsByRoute(ctx, params.ID)
	if err != nil {
		return db.PublicRoute{}, nil, err
	}
	existingIDs := make(map[int64]struct{}, len(existingTargets))
	for _, target := range existingTargets {
		existingIDs[target.ID] = struct{}{}
	}
	retainedIDs := make(map[int64]struct{}, len(targets))
	for _, target := range targets {
		if target.ID > 0 {
			retainedIDs[target.ID] = struct{}{}
		}
	}
	// Free final position values before applying the submitted order. Existing
	// targets move to a route-local temporary range so swaps cannot collide with
	// UNIQUE(route_id, position); omitted targets are replacements and can be
	// removed before new rows are inserted.
	for _, target := range existingTargets {
		if _, retained := retainedIDs[target.ID]; !retained {
			if err := qtx.DeletePublicRouteTarget(ctx, target.ID); err != nil {
				return db.PublicRoute{}, nil, err
			}
			delete(existingIDs, target.ID)
			continue
		}
		staged := publicRouteTargetStoredUpdateParams(target)
		staged.Position = -target.ID
		if _, err := qtx.UpdatePublicRouteTarget(ctx, staged); err != nil {
			return db.PublicRoute{}, nil, err
		}
	}
	storedTargets := make([]db.PublicRouteTarget, 0, len(targets))
	for idx, target := range targets {
		target.Params.RouteID = params.ID
		target.Params.Position = int64(idx)
		var stored db.PublicRouteTarget
		if target.ID > 0 {
			if _, ok := existingIDs[target.ID]; !ok {
				return db.PublicRoute{}, nil, fmt.Errorf("route target %d does not belong to route %d", target.ID, params.ID)
			}
			stored, err = qtx.UpdatePublicRouteTarget(ctx, publicRouteTargetUpdateParams(target.ID, target.Params))
			if err == nil {
				err = qtx.DeletePublicRouteTargetUpstreamHeaders(ctx, target.ID)
			}
			if err == nil {
				err = qtx.DeletePublicRouteTargetResponseHeaders(ctx, target.ID)
			}
			delete(existingIDs, target.ID)
		} else {
			stored, err = qtx.CreatePublicRouteTarget(ctx, target.Params)
		}
		if err != nil {
			return db.PublicRoute{}, nil, err
		}
		if err := insertPublicRouteTargetHeaders(ctx, qtx, stored.ID, target); err != nil {
			return db.PublicRoute{}, nil, err
		}
		storedTargets = append(storedTargets, stored)
	}
	for id := range existingIDs {
		if err := qtx.DeletePublicRouteTarget(ctx, id); err != nil {
			return db.PublicRoute{}, nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return db.PublicRoute{}, nil, err
	}
	return route, storedTargets, nil
}

func insertPublicRouteTargets(
	ctx context.Context,
	queries *db.Queries,
	routeID int64,
	targets []publicRouteTargetMutationInput,
) ([]db.PublicRouteTarget, error) {
	storedTargets := make([]db.PublicRouteTarget, 0, len(targets))
	for idx, target := range targets {
		params := target.Params
		params.RouteID = routeID
		params.Position = int64(idx)
		stored, err := queries.CreatePublicRouteTarget(ctx, params)
		if err != nil {
			return nil, err
		}
		if err := insertPublicRouteTargetHeaders(ctx, queries, stored.ID, target); err != nil {
			return nil, err
		}
		storedTargets = append(storedTargets, stored)
	}
	return storedTargets, nil
}

func insertPublicRouteTargetHeaders(ctx context.Context, queries *db.Queries, targetID int64, target publicRouteTargetMutationInput) error {
	for headerIdx, header := range target.UpstreamHeaders {
		if _, err := queries.CreatePublicRouteTargetUpstreamHeader(ctx, db.CreatePublicRouteTargetUpstreamHeaderParams{
			TargetID:  targetID,
			Position:  int64(headerIdx),
			Name:      header.Name,
			Value:     header.Value,
			Sensitive: header.Sensitive,
		}); err != nil {
			return err
		}
	}
	for headerIdx, header := range target.ResponseHeaders {
		if _, err := queries.CreatePublicRouteTargetResponseHeader(ctx, db.CreatePublicRouteTargetResponseHeaderParams{
			TargetID: targetID,
			Position: int64(headerIdx),
			Name:     header.Name,
			Value:    header.Value,
		}); err != nil {
			return err
		}
	}
	return nil
}

func publicRouteTargetUpdateParams(id int64, params db.CreatePublicRouteTargetParams) db.UpdatePublicRouteTargetParams {
	return db.UpdatePublicRouteTargetParams{
		ID: id, RouteID: params.RouteID, Name: params.Name, Position: params.Position,
		PriorityGroup: params.PriorityGroup, Weight: params.Weight, Enabled: params.Enabled,
		TargetType: params.TargetType, Url: params.Url, Transport: params.Transport,
		AgentSelectorJson: params.AgentSelectorJson, AgentLoadBalancing: params.AgentLoadBalancing,
		DestinationPolicyJson: params.DestinationPolicyJson,
		TlsSkipVerify:         params.TlsSkipVerify, UpstreamBasicAuthEnabled: params.UpstreamBasicAuthEnabled,
		UpstreamBasicAuthUsername: params.UpstreamBasicAuthUsername, UpstreamBasicAuthPassword: params.UpstreamBasicAuthPassword,
		UpstreamResponseHeaderTimeoutMillis: params.UpstreamResponseHeaderTimeoutMillis,
		HealthCheckEnabled:                  params.HealthCheckEnabled, HealthCheckMethod: params.HealthCheckMethod,
		HealthCheckPath: params.HealthCheckPath, HealthCheckIntervalMillis: params.HealthCheckIntervalMillis,
		HealthCheckTimeoutMillis: params.HealthCheckTimeoutMillis, HealthCheckHealthyThreshold: params.HealthCheckHealthyThreshold,
		HealthCheckUnhealthyThreshold: params.HealthCheckUnhealthyThreshold,
		HealthCheckExpectedStatusMin:  params.HealthCheckExpectedStatusMin, HealthCheckExpectedStatusMax: params.HealthCheckExpectedStatusMax,
		StaticStatusCode: params.StaticStatusCode, StaticResponseBody: params.StaticResponseBody,
		StaticResponseBodyMode: params.StaticResponseBodyMode, StaticResponseTemplateID: params.StaticResponseTemplateID,
	}
}

func publicRouteTargetStoredUpdateParams(target db.PublicRouteTarget) db.UpdatePublicRouteTargetParams {
	return db.UpdatePublicRouteTargetParams{
		ID: target.ID, RouteID: target.RouteID, Name: target.Name, Position: target.Position,
		PriorityGroup: target.PriorityGroup, Weight: target.Weight, Enabled: target.Enabled,
		TargetType: target.TargetType, Url: target.Url, Transport: target.Transport,
		AgentSelectorJson: target.AgentSelectorJson, AgentLoadBalancing: target.AgentLoadBalancing,
		DestinationPolicyJson: target.DestinationPolicyJson,
		TlsSkipVerify:         target.TlsSkipVerify, UpstreamBasicAuthEnabled: target.UpstreamBasicAuthEnabled,
		UpstreamBasicAuthUsername: target.UpstreamBasicAuthUsername, UpstreamBasicAuthPassword: target.UpstreamBasicAuthPassword,
		UpstreamResponseHeaderTimeoutMillis: target.UpstreamResponseHeaderTimeoutMillis,
		HealthCheckEnabled:                  target.HealthCheckEnabled, HealthCheckMethod: target.HealthCheckMethod,
		HealthCheckPath: target.HealthCheckPath, HealthCheckIntervalMillis: target.HealthCheckIntervalMillis,
		HealthCheckTimeoutMillis: target.HealthCheckTimeoutMillis, HealthCheckHealthyThreshold: target.HealthCheckHealthyThreshold,
		HealthCheckUnhealthyThreshold: target.HealthCheckUnhealthyThreshold,
		HealthCheckExpectedStatusMin:  target.HealthCheckExpectedStatusMin, HealthCheckExpectedStatusMax: target.HealthCheckExpectedStatusMax,
		StaticStatusCode: target.StaticStatusCode, StaticResponseBody: target.StaticResponseBody,
		StaticResponseBodyMode: target.StaticResponseBodyMode, StaticResponseTemplateID: target.StaticResponseTemplateID,
	}
}

func (a *App) DeletePublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DeletePublicRouteRequest],
) (*connect.Response[p2pstreamv1.DeletePublicRouteResponse], error) {
	if _, err := a.requireAdmin(ctx, req.Header()); err != nil {
		return nil, err
	}
	return a.publicConfigService().deletePublicRoute(ctx, req)
}

func (s *publicConfigService) deletePublicRoute(
	ctx context.Context,
	req *connect.Request[p2pstreamv1.DeletePublicRouteRequest],
) (*connect.Response[p2pstreamv1.DeletePublicRouteResponse], error) {
	a := s.app
	if err := s.db.DeletePublicRoute(ctx, req.Msg.Id); err != nil {
		return nil, publicDBError(err)
	}
	if err := a.refreshPublicProxySnapshot(ctx); err != nil {
		return nil, err
	}
	return connect.NewResponse(&p2pstreamv1.DeletePublicRouteResponse{}), nil
}
