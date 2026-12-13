package db

import (
	"context"
	"database/sql"
)

// The authenticated projections use SQL expressions. sqlc gives each
// projection a distinct row type, so expose the canonical models here.

func (q *Queries) ListEnvironments(ctx context.Context) ([]Environment, error) {
	rows, err := q.ListEnvironmentsSecrets(ctx)
	if err != nil {
		return nil, err
	}
	var result []Environment
	for _, row := range rows {
		result = append(result, Environment(row))
	}
	return result, nil
}

func (q *Queries) GetEnvironment(ctx context.Context, id int64) (Environment, error) {
	rows, err := q.GetEnvironmentSecrets(ctx, id)
	return Environment(rows), err
}

type CreateEnvironmentParams = CreateEnvironmentSecretsParams

func (q *Queries) CreateEnvironment(ctx context.Context, arg CreateEnvironmentParams) (Environment, error) {
	rows, err := q.CreateEnvironmentSecrets(ctx, arg)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

type UpdateEnvironmentParams = UpdateEnvironmentSecretsParams

func (q *Queries) UpdateEnvironment(ctx context.Context, arg UpdateEnvironmentParams) (Environment, error) {
	rows, err := q.UpdateEnvironmentSecrets(ctx, arg)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

func (q *Queries) ClearEnvironmentTrust(ctx context.Context, id int64) (Environment, error) {
	rows, err := q.ClearEnvironmentTrustSecrets(ctx, id)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

type UpdateEnvironmentObservedCertificateParams = UpdateEnvironmentObservedCertificateSecretsParams

func (q *Queries) UpdateEnvironmentObservedCertificate(ctx context.Context, arg UpdateEnvironmentObservedCertificateParams) (Environment, error) {
	rows, err := q.UpdateEnvironmentObservedCertificateSecrets(ctx, arg)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

type TrustEnvironmentCertificateParams = TrustEnvironmentCertificateSecretsParams

func (q *Queries) TrustEnvironmentCertificate(ctx context.Context, arg TrustEnvironmentCertificateParams) (Environment, error) {
	rows, err := q.TrustEnvironmentCertificateSecrets(ctx, arg)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

type UpdateEnvironmentCheckResultParams = UpdateEnvironmentCheckResultSecretsParams

func (q *Queries) UpdateEnvironmentCheckResult(ctx context.Context, arg UpdateEnvironmentCheckResultParams) (Environment, error) {
	rows, err := q.UpdateEnvironmentCheckResultSecrets(ctx, arg)
	return projectEnvironment(CreateEnvironmentSecretsRow(rows)), err
}

func (q *Queries) ListPublicRouteTargets(ctx context.Context) ([]PublicRouteTarget, error) {
	rows, err := q.ListPublicRouteTargetsSecrets(ctx)
	if err != nil {
		return nil, err
	}
	var result []PublicRouteTarget
	for _, row := range rows {
		result = append(result, PublicRouteTarget(row))
	}
	return result, nil
}

func (q *Queries) ListPublicRouteTargetsByRoute(ctx context.Context, routeID int64) ([]PublicRouteTarget, error) {
	rows, err := q.ListPublicRouteTargetsByRouteSecrets(ctx, routeID)
	if err != nil {
		return nil, err
	}
	var result []PublicRouteTarget
	for _, row := range rows {
		result = append(result, PublicRouteTarget(row))
	}
	return result, nil
}

func (q *Queries) GetPublicRouteTarget(ctx context.Context, id int64) (PublicRouteTarget, error) {
	rows, err := q.GetPublicRouteTargetSecrets(ctx, id)
	return PublicRouteTarget(rows), err
}

type CreatePublicRouteTargetParams = CreatePublicRouteTargetSecretsParams

func (q *Queries) CreatePublicRouteTarget(ctx context.Context, arg CreatePublicRouteTargetParams) (PublicRouteTarget, error) {
	rows, err := q.CreatePublicRouteTargetSecrets(ctx, arg)
	return projectPublicRouteTarget(CreatePublicRouteTargetSecretsRow(rows)), err
}

type UpdatePublicRouteTargetParams = UpdatePublicRouteTargetSecretsParams

func (q *Queries) UpdatePublicRouteTarget(ctx context.Context, arg UpdatePublicRouteTargetParams) (PublicRouteTarget, error) {
	rows, err := q.UpdatePublicRouteTargetSecrets(ctx, arg)
	return projectPublicRouteTarget(CreatePublicRouteTargetSecretsRow(rows)), err
}

func (q *Queries) ListPublicRouteTargetUpstreamHeaders(ctx context.Context) ([]PublicRouteTargetUpstreamHeader, error) {
	rows, err := q.ListPublicRouteTargetUpstreamHeadersSecrets(ctx)
	if err != nil {
		return nil, err
	}
	var result []PublicRouteTargetUpstreamHeader
	for _, row := range rows {
		result = append(result, PublicRouteTargetUpstreamHeader(row))
	}
	return result, nil
}

func (q *Queries) ListPublicRouteTargetUpstreamHeadersByTarget(ctx context.Context, targetID int64) ([]PublicRouteTargetUpstreamHeader, error) {
	rows, err := q.ListPublicRouteTargetUpstreamHeadersByTargetSecrets(ctx, targetID)
	if err != nil {
		return nil, err
	}
	var result []PublicRouteTargetUpstreamHeader
	for _, row := range rows {
		result = append(result, PublicRouteTargetUpstreamHeader(row))
	}
	return result, nil
}

type CreatePublicRouteTargetUpstreamHeaderParams = CreatePublicRouteTargetUpstreamHeaderSecretsParams

func (q *Queries) CreatePublicRouteTargetUpstreamHeader(ctx context.Context, arg CreatePublicRouteTargetUpstreamHeaderParams) (PublicRouteTargetUpstreamHeader, error) {
	rows, err := q.CreatePublicRouteTargetUpstreamHeaderSecrets(ctx, arg)
	return projectPublicRouteTargetUpstreamHeader(CreatePublicRouteTargetUpstreamHeaderSecretsRow(rows)), err
}

type CreatePublicTlsDnsCredentialParams = CreatePublicTlsDnsCredentialSecretsParams

func (q *Queries) CreatePublicTlsDnsCredential(ctx context.Context, arg CreatePublicTlsDnsCredentialParams) (PublicTlsDnsCredential, error) {
	rows, err := q.CreatePublicTlsDnsCredentialSecrets(ctx, arg)
	return projectPublicTlsDnsCredential(CreatePublicTlsDnsCredentialSecretsRow(rows)), err
}

func (q *Queries) ListPublicTlsDnsCredentials(ctx context.Context) ([]PublicTlsDnsCredential, error) {
	rows, err := q.ListPublicTlsDnsCredentialsSecrets(ctx)
	if err != nil {
		return nil, err
	}
	var result []PublicTlsDnsCredential
	for _, row := range rows {
		result = append(result, PublicTlsDnsCredential(row))
	}
	return result, nil
}

func (q *Queries) GetPublicTlsDnsCredential(ctx context.Context, id int64) (PublicTlsDnsCredential, error) {
	rows, err := q.GetPublicTlsDnsCredentialSecrets(ctx, id)
	return PublicTlsDnsCredential(rows), err
}

type UpdatePublicTlsDnsCredentialParams = UpdatePublicTlsDnsCredentialSecretsParams

func (q *Queries) UpdatePublicTlsDnsCredential(ctx context.Context, arg UpdatePublicTlsDnsCredentialParams) (PublicTlsDnsCredential, error) {
	rows, err := q.UpdatePublicTlsDnsCredentialSecrets(ctx, arg)
	return projectPublicTlsDnsCredential(CreatePublicTlsDnsCredentialSecretsRow(rows)), err
}

func (q *Queries) ListPublicWafCaptchaProviders(ctx context.Context) ([]PublicWafCaptchaProvider, error) {
	rows, err := q.ListPublicWafCaptchaProvidersSecrets(ctx)
	if err != nil {
		return nil, err
	}
	var result []PublicWafCaptchaProvider
	for _, row := range rows {
		result = append(result, PublicWafCaptchaProvider(row))
	}
	return result, nil
}

func (q *Queries) GetPublicWafCaptchaProvider(ctx context.Context, id int64) (PublicWafCaptchaProvider, error) {
	rows, err := q.GetPublicWafCaptchaProviderSecrets(ctx, id)
	return PublicWafCaptchaProvider(rows), err
}

type CreatePublicWafCaptchaProviderParams = CreatePublicWafCaptchaProviderSecretsParams

func (q *Queries) CreatePublicWafCaptchaProvider(ctx context.Context, arg CreatePublicWafCaptchaProviderParams) (PublicWafCaptchaProvider, error) {
	rows, err := q.CreatePublicWafCaptchaProviderSecrets(ctx, arg)
	return projectPublicWafCaptchaProvider(CreatePublicWafCaptchaProviderSecretsRow(rows)), err
}

type UpdatePublicWafCaptchaProviderParams = UpdatePublicWafCaptchaProviderSecretsParams

func (q *Queries) UpdatePublicWafCaptchaProvider(ctx context.Context, arg UpdatePublicWafCaptchaProviderParams) (PublicWafCaptchaProvider, error) {
	rows, err := q.UpdatePublicWafCaptchaProviderSecrets(ctx, arg)
	return projectPublicWafCaptchaProvider(CreatePublicWafCaptchaProviderSecretsRow(rows)), err
}

func (q *Queries) GetPublicWafSettings(ctx context.Context) (PublicWafSetting, error) {
	rows, err := q.GetPublicWafSettingsSecrets(ctx)
	return PublicWafSetting(rows), err
}

func (q *Queries) UpsertPublicWafSettings(ctx context.Context, cookieSigningSecret string) (PublicWafSetting, error) {
	rows, err := q.UpsertPublicWafSettingsSecrets(ctx, cookieSigningSecret)
	return projectPublicWafSetting(UpsertPublicWafSettingsSecretsRow(rows)), err
}

func (q *Queries) GetPublicGeoIpSettings(ctx context.Context) (PublicGeoIpSetting, error) {
	rows, err := q.GetPublicGeoIpSettingsSecrets(ctx)
	return PublicGeoIpSetting(rows), err
}

func (q *Queries) UpsertPublicGeoIpSettingsDefaults(ctx context.Context) (PublicGeoIpSetting, error) {
	rows, err := q.UpsertPublicGeoIpSettingsDefaultsSecrets(ctx)
	return projectPublicGeoIpSetting(UpsertPublicGeoIpSettingsDefaultsSecretsRow(rows)), err
}

type UpdatePublicGeoIpSettingsParams = UpdatePublicGeoIpSettingsSecretsParams

func (q *Queries) UpdatePublicGeoIpSettings(ctx context.Context, arg UpdatePublicGeoIpSettingsParams) (PublicGeoIpSetting, error) {
	rows, err := q.UpdatePublicGeoIpSettingsSecrets(ctx, arg)
	return projectPublicGeoIpSetting(UpsertPublicGeoIpSettingsDefaultsSecretsRow(rows)), err
}

func (q *Queries) SetPublicGeoIpUpdateAttempt(ctx context.Context, lastUpdateAttemptAt sql.NullTime) (PublicGeoIpSetting, error) {
	rows, err := q.SetPublicGeoIpUpdateAttemptSecrets(ctx, lastUpdateAttemptAt)
	return projectPublicGeoIpSetting(UpsertPublicGeoIpSettingsDefaultsSecretsRow(rows)), err
}

type SetPublicGeoIpUpdateSuccessParams = SetPublicGeoIpUpdateSuccessSecretsParams

func (q *Queries) SetPublicGeoIpUpdateSuccess(ctx context.Context, arg SetPublicGeoIpUpdateSuccessParams) (PublicGeoIpSetting, error) {
	rows, err := q.SetPublicGeoIpUpdateSuccessSecrets(ctx, arg)
	return projectPublicGeoIpSetting(UpsertPublicGeoIpSettingsDefaultsSecretsRow(rows)), err
}

type SetPublicGeoIpUpdateErrorParams = SetPublicGeoIpUpdateErrorSecretsParams

func (q *Queries) SetPublicGeoIpUpdateError(ctx context.Context, arg SetPublicGeoIpUpdateErrorParams) (PublicGeoIpSetting, error) {
	rows, err := q.SetPublicGeoIpUpdateErrorSecrets(ctx, arg)
	return projectPublicGeoIpSetting(UpsertPublicGeoIpSettingsDefaultsSecretsRow(rows)), err
}

func projectEnvironment(rows CreateEnvironmentSecretsRow) Environment {
	return Environment{
		ID:                            rows.ID,
		Name:                          rows.Name,
		ManagementUrl:                 rows.ManagementUrl,
		Transport:                     rows.Transport,
		AgentID:                       rows.AgentID,
		AccessToken:                   rows.Column6,
		TrustedCertificatePem:         rows.TrustedCertificatePem,
		TrustedCertificateSha256:      rows.TrustedCertificateSha256,
		TrustedCertificateSubject:     rows.TrustedCertificateSubject,
		TrustedCertificateNotAfter:    rows.TrustedCertificateNotAfter,
		LastObservedCertificatePem:    rows.LastObservedCertificatePem,
		LastObservedCertificateSha256: rows.LastObservedCertificateSha256,
		ResponseHeaderTimeoutMillis:   rows.ResponseHeaderTimeoutMillis,
		Enabled:                       rows.Enabled,
		LastCheckedAt:                 rows.LastCheckedAt,
		LastError:                     rows.LastError,
		CreatedAt:                     rows.CreatedAt,
		UpdatedAt:                     rows.UpdatedAt,
	}
}

func projectPublicRouteTarget(rows CreatePublicRouteTargetSecretsRow) PublicRouteTarget {
	return PublicRouteTarget{
		ID:                                  rows.ID,
		RouteID:                             rows.RouteID,
		Name:                                rows.Name,
		Position:                            rows.Position,
		PriorityGroup:                       rows.PriorityGroup,
		Weight:                              rows.Weight,
		Enabled:                             rows.Enabled,
		TargetType:                          rows.TargetType,
		Url:                                 rows.Url,
		Transport:                           rows.Transport,
		AgentSelectorJson:                   rows.AgentSelectorJson,
		AgentLoadBalancing:                  rows.AgentLoadBalancing,
		TlsSkipVerify:                       rows.TlsSkipVerify,
		UpstreamBasicAuthEnabled:            rows.UpstreamBasicAuthEnabled,
		UpstreamBasicAuthUsername:           rows.UpstreamBasicAuthUsername,
		UpstreamBasicAuthPassword:           rows.Column16,
		UpstreamResponseHeaderTimeoutMillis: rows.UpstreamResponseHeaderTimeoutMillis,
		HealthCheckEnabled:                  rows.HealthCheckEnabled,
		HealthCheckMethod:                   rows.HealthCheckMethod,
		HealthCheckPath:                     rows.HealthCheckPath,
		HealthCheckIntervalMillis:           rows.HealthCheckIntervalMillis,
		HealthCheckTimeoutMillis:            rows.HealthCheckTimeoutMillis,
		HealthCheckHealthyThreshold:         rows.HealthCheckHealthyThreshold,
		HealthCheckUnhealthyThreshold:       rows.HealthCheckUnhealthyThreshold,
		HealthCheckExpectedStatusMin:        rows.HealthCheckExpectedStatusMin,
		HealthCheckExpectedStatusMax:        rows.HealthCheckExpectedStatusMax,
		StaticStatusCode:                    rows.StaticStatusCode,
		StaticResponseBody:                  rows.StaticResponseBody,
		StaticResponseBodyMode:              rows.StaticResponseBodyMode,
		StaticResponseTemplateID:            rows.StaticResponseTemplateID,
		CreatedAt:                           rows.CreatedAt,
		UpdatedAt:                           rows.UpdatedAt,
		DestinationPolicyJson:               rows.DestinationPolicyJson,
	}
}

func projectPublicRouteTargetUpstreamHeader(rows CreatePublicRouteTargetUpstreamHeaderSecretsRow) PublicRouteTargetUpstreamHeader {
	return PublicRouteTargetUpstreamHeader{
		ID:        rows.ID,
		TargetID:  rows.TargetID,
		Position:  rows.Position,
		Name:      rows.Name,
		Value:     rows.Column5,
		Sensitive: rows.Sensitive,
		CreatedAt: rows.CreatedAt,
		UpdatedAt: rows.UpdatedAt,
	}
}

func projectPublicTlsDnsCredential(rows CreatePublicTlsDnsCredentialSecretsRow) PublicTlsDnsCredential {
	return PublicTlsDnsCredential{
		ID:               rows.ID,
		Name:             rows.Name,
		Provider:         rows.Provider,
		CloudflareZoneID: rows.CloudflareZoneID,
		ApiToken:         rows.Column5,
		Enabled:          rows.Enabled,
		CreatedAt:        rows.CreatedAt,
		UpdatedAt:        rows.UpdatedAt,
	}
}

func projectPublicWafCaptchaProvider(rows CreatePublicWafCaptchaProviderSecretsRow) PublicWafCaptchaProvider {
	return PublicWafCaptchaProvider{
		ID:           rows.ID,
		Name:         rows.Name,
		ProviderType: rows.ProviderType,
		SiteKey:      rows.SiteKey,
		SecretKey:    rows.Column5,
		Enabled:      rows.Enabled,
		CreatedAt:    rows.CreatedAt,
		UpdatedAt:    rows.UpdatedAt,
	}
}

func projectPublicWafSetting(rows UpsertPublicWafSettingsSecretsRow) PublicWafSetting {
	return PublicWafSetting{
		ID:                  rows.ID,
		CookieSigningSecret: rows.Column2,
		CreatedAt:           rows.CreatedAt,
		UpdatedAt:           rows.UpdatedAt,
	}
}

func projectPublicGeoIpSetting(rows UpsertPublicGeoIpSettingsDefaultsSecretsRow) PublicGeoIpSetting {
	return PublicGeoIpSetting{
		ID:                  rows.ID,
		Enabled:             rows.Enabled,
		MaxmindAccountID:    rows.MaxmindAccountID,
		MaxmindLicenseKey:   rows.Column4,
		DatabaseType:        rows.DatabaseType,
		DatabaseBuildAt:     rows.DatabaseBuildAt,
		LastUpdateAttemptAt: rows.LastUpdateAttemptAt,
		LastUpdateSuccessAt: rows.LastUpdateSuccessAt,
		LastUpdateError:     rows.LastUpdateError,
		CreatedAt:           rows.CreatedAt,
		UpdatedAt:           rows.UpdatedAt,
	}
}
