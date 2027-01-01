// Package cloudsigmaapi implements the provider-owned HTTP transport.
package cloudsigmaapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const responseLimit = 1048576
const requestTimeout = 60 * time.Second

type doer interface {
	Do(*http.Request) (*http.Response, error)
}
type Client struct {
	transport                                  doer
	base, username, password, token, userAgent string
}

var locationLabel = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// New constructs a fixed-policy client. No arbitrary endpoint is accepted.
func New(location, username, password, userAgent string) (*Client, error) {
	return newClient(location, username, password, "", userAgent)
}

// NewToken constructs a fixed-policy bearer-token client for native API paths.
// It shares the same endpoint and redirect policy as Basic clients.
func NewToken(location, token, userAgent string) (*Client, error) {
	if token == "" {
		return nil, &Error{Category: "transport"}
	}
	return newClient(location, "", "", token, userAgent)
}

// Endpoint returns the API base URL for a location code. Partner locations use
// the domains published at https://docs.cloudsigma.com/en/latest/general.html#api-endpoint
// and by the locations API.
func Endpoint(location string) (string, error) {
	location = strings.ToLower(location)
	if !locationLabel.MatchString(location) {
		return "", &Error{Category: "transport"}
	}
	host := location + ".cloudsigma.com"
	switch location {
	case "cai":
		host = "cai.cloudadore.com"
	case "dub":
		host = "ec.servecentric.com"
	case "gbe":
		host = "cloud.mascom.bw"
	case "gbe2":
		host = "clouddr.mascom.bw"
	case "mty":
		host = "mty.stratospherecloud.com"
	case "pom":
		host = "kumulcloud.com.pg"
	case "ruh":
		host = "ruh.cld.v2.sa"
	case "adb":
		host = "siaflex.cloud"
	case "wdc":
		host = "wdc.alpha3cloud.com"
	}
	return "https://" + host + "/api/2.0/", nil
}

func newClient(location, username, password, token, userAgent string) (*Client, error) {
	base, err := Endpoint(location)
	if err != nil {
		return nil, err
	}
	var transport http.RoundTripper
	// A caller-provided default client transport is the narrow test/integration
	// seam. Production uses the standard transport clone with compression
	// disabled; the fixed API base and redirect policy remain provider-owned.
	if http.DefaultClient != nil && http.DefaultClient.Transport != nil {
		transport = http.DefaultClient.Transport
	} else {
		t, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, &Error{Category: "transport"}
		}
		clone := t.Clone()
		clone.DisableCompression = true
		transport = clone
	}
	h := &http.Client{Transport: transport, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{transport: h, base: base, username: username, password: password, token: token, userAgent: userAgent}, nil
}

func (c *Client) authenticate(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
		return
	}
	req.SetBasicAuth(c.username, c.password)
}

type readEndpoint uint8

const (
	profileEndpoint readEndpoint = iota
	locationsEndpoint
	licensesEndpoint
	subscriptionsEndpoint
	libraryDrivesEndpoint
	libraryDriveEndpoint
	drivesEndpoint
	driveEndpoint
	ipsEndpoint
	ipEndpoint
	vlansEndpoint
	vlanEndpoint
	tagsEndpoint
	tagPageEndpoint
	remoteSnapshotEndpoint
	virtualRouterEndpoint
	virtualRouterSchemaEndpoint
	snapshotEndpoint
	snapshotsEndpoint
	pubkeyEndpoint
	keypairEndpoint
	keypairsEndpoint
	serverEndpoint
	serversEndpoint
	capabilitiesEndpoint
	jobsEndpoint
	jobEndpoint
	backupSchedulersEndpoint
	backupSchedulerEndpoint
	currentUsageEndpoint
	usageEndpoint
	balanceEndpoint
	burstUsageEndpoint
	dailyBurstUsageEndpoint
	pricingEndpoint
	discountEndpoint
	ledgerEndpoint
	logsEndpoint
	virtualRoutersEndpoint
	notificationContactsEndpoint
	notificationPreferencesEndpoint
	aclsEndpoint
)

func (c *Client) get(ctx context.Context, endpoint readEndpoint) (any, error) {
	return c.getLibraryDrives(ctx, endpoint, "")
}

// getLibraryDrives accepts routes only from the closed endpoint methods.
func (c *Client) getLibraryDrives(ctx context.Context, endpoint readEndpoint, libraryRoute string) (any, error) {
	return c.getLibraryDrivesContext(ctx, endpoint, libraryRoute, true)
}

func (c *Client) getLibraryDrivesContext(ctx context.Context, endpoint readEndpoint, libraryRoute string, bounded bool) (any, error) {
	route := ""
	switch endpoint {
	case remoteSnapshotEndpoint, virtualRouterEndpoint, virtualRouterSchemaEndpoint, tagPageEndpoint, libraryDrivesEndpoint, libraryDriveEndpoint, drivesEndpoint, driveEndpoint, ipsEndpoint, ipEndpoint, vlansEndpoint, vlanEndpoint, snapshotEndpoint, snapshotsEndpoint, pubkeyEndpoint, keypairEndpoint, keypairsEndpoint, serverEndpoint, serversEndpoint, capabilitiesEndpoint, jobsEndpoint, jobEndpoint, backupSchedulersEndpoint, backupSchedulerEndpoint, currentUsageEndpoint, usageEndpoint, balanceEndpoint, burstUsageEndpoint, dailyBurstUsageEndpoint, pricingEndpoint, discountEndpoint, ledgerEndpoint, logsEndpoint, virtualRoutersEndpoint, notificationContactsEndpoint, notificationPreferencesEndpoint, aclsEndpoint:
		route = libraryRoute
	case tagsEndpoint:
		route = "tags/"
		if libraryRoute != "" {
			route = libraryRoute
		}
	case profileEndpoint:
		route = "profile/"
	case locationsEndpoint:
		route = "locations/"
	case subscriptionsEndpoint:
		route = "subscriptions/"
	case licensesEndpoint:
		route = "licenses/"
	default:
		return nil, &Error{Category: "transport"}
	}
	transport := c.transport
	if bounded {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	} else if h, ok := transport.(*http.Client); ok {
		clone := *h
		clone.Timeout = 0
		transport = &clone
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+route, nil)
	if err != nil {
		return nil, &Error{Category: "transport"}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("User-Agent", c.userAgent)
	c.authenticate(req)
	resp, err := transport.Do(req)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		category := "transport"
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			category = "cancelled"
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			category = "timeout"
		}
		return nil, &Error{Category: category}
	}
	if resp == nil {
		return nil, &Error{Category: "transport"}
	}
	failure := func(category string) error {
		return &Error{Category: category, Status: resp.StatusCode, RequestID: requestID(resp.Header.Get("X-REQUEST-ID"))}
	}
	if resp.StatusCode != http.StatusOK {
		category := "http_status"
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			category = "unexpected_status"
		}
		return nil, failure(category)
	}
	encoding := resp.Header.Get("Content-Encoding")
	if encoding != "" && !strings.EqualFold(encoding, "identity") {
		return nil, failure("unsupported_encoding")
	}
	if resp.Body == nil {
		return nil, failure("decode_error")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, responseLimit+1))
	if err != nil {
		category := "transport"
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			category = "cancelled"
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			category = "timeout"
		}
		return nil, failure(category)
	}
	if err := ctx.Err(); err != nil {
		category := "cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			category = "timeout"
		}
		return nil, failure(category)
	}
	if len(body) > responseLimit {
		return nil, failure("response_too_large")
	}
	var result any
	switch endpoint {
	case serverEndpoint:
		result, err = decodeServer(body)
	case serversEndpoint:
		result, err = decodeServers(body)
	case keypairEndpoint:
		result, err = decodeKeypair(body)
	case keypairsEndpoint:
		result, err = decodeKeypairs(body)
	case pubkeyEndpoint:
		result, err = decodePubkey(body)
	case snapshotEndpoint:
		result, err = decodeSnapshot(body)
	case snapshotsEndpoint:
		result, err = decodeSnapshots(body)
	case remoteSnapshotEndpoint:
		result, err = decodeRemoteSnapshot(body)
	case virtualRouterEndpoint:
		result, err = decodeVirtualRouter(body)
	case virtualRouterSchemaEndpoint:
		result, err = decodeVirtualRouterSchema(body)
	case tagPageEndpoint:
		result, err = decodeTagPage(body)
	case tagsEndpoint:
		if libraryRoute != "" {
			result, err = decodeTag(body)
		} else {
			result, err = decodeTags(body)
		}
	case vlansEndpoint:
		result, err = decodeVLANs(body)
	case vlanEndpoint:
		result, err = decodeVLAN(body)
	case ipsEndpoint:
		result, err = decodeIPs(body)
	case ipEndpoint:
		result, err = decodeIP(body)
	case drivesEndpoint:
		result, err = decodeDrives(body)
	case driveEndpoint:
		result, err = decodeDrive(body)
	case libraryDrivesEndpoint:
		result, err = decodeLibraryDrives(body)
	case libraryDriveEndpoint:
		result, err = decodeLibraryDrive(body)
	case profileEndpoint:
		result, err = decodeProfile(body)
	case locationsEndpoint:
		result, err = decodeLocations(body)
	case subscriptionsEndpoint:
		result, err = decodeSubscriptions(body)
	case licensesEndpoint:
		result, err = decodeLicenses(body)
	case capabilitiesEndpoint:
		result, err = decodeCapabilities(body)
	case jobsEndpoint:
		result, err = decodeJobs(body)
	case jobEndpoint:
		result, err = decodeJob(body)
	case backupSchedulersEndpoint:
		result, err = decodeRawCollection(body)
	case backupSchedulerEndpoint:
		result, err = decodeRawObject(body)
	case currentUsageEndpoint:
		result, err = decodeCurrentUsage(body)
	case usageEndpoint, balanceEndpoint, burstUsageEndpoint, dailyBurstUsageEndpoint, pricingEndpoint, discountEndpoint, ledgerEndpoint, logsEndpoint, virtualRoutersEndpoint, notificationContactsEndpoint, notificationPreferencesEndpoint, aclsEndpoint:
		result, err = decodeDynamicDocument(body)
	}
	if err != nil {
		return nil, failure("decode_error")
	}
	if err := ctx.Err(); err != nil {
		category := "cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			category = "timeout"
		}
		return nil, failure(category)
	}
	return result, nil
}
