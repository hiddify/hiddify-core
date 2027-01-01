# Protocol Documentation
<a name="top"></a>

## Table of Contents

- [v2/hcommon/common.proto](#v2_hcommon_common-proto)
    - [Empty](#hcommon-Empty)
    - [Response](#hcommon-Response)
  
    - [ResponseCode](#hcommon-ResponseCode)
  
- [v2/profile/profile_service.proto](#v2_profile_profile_service-proto)
    - [AddProfileRequest](#profile-AddProfileRequest)
    - [MultiProfilesResponse](#profile-MultiProfilesResponse)
    - [ProfileRequest](#profile-ProfileRequest)
    - [ProfileResponse](#profile-ProfileResponse)
  
    - [ProfileService](#profile-ProfileService)
  
- [v2/profile/profile.proto](#v2_profile_profile-proto)
    - [ProfileEntity](#profile-ProfileEntity)
    - [ProfileOptions](#profile-ProfileOptions)
    - [SubscriptionInfo](#profile-SubscriptionInfo)
  
- [v2/config/route_rule.proto](#v2_config_route_rule-proto)
    - [RouteRule](#config-RouteRule)
    - [Rule](#config-Rule)
  
    - [Network](#config-Network)
    - [Outbound](#config-Outbound)
    - [Protocol](#config-Protocol)
  
- [v2/ezytel/ezytel_service.proto](#v2_ezytel_ezytel_service-proto)
    - [Ezytel](#ezytel-Ezytel)
  
- [v2/ezytel/ezytel.proto](#v2_ezytel_ezytel-proto)
    - [ChannelInfo](#ezytel-ChannelInfo)
    - [ChannelInfoRequest](#ezytel-ChannelInfoRequest)
    - [ChannelMessagesRequest](#ezytel-ChannelMessagesRequest)
    - [ChannelMessagesResponse](#ezytel-ChannelMessagesResponse)
    - [ParseChannelsRequest](#ezytel-ParseChannelsRequest)
    - [ParseChannelsResponse](#ezytel-ParseChannelsResponse)
    - [ProxyImageRequest](#ezytel-ProxyImageRequest)
    - [ProxyImageResponse](#ezytel-ProxyImageResponse)
  
- [v2/hcore/hcore.proto](#v2_hcore_hcore-proto)
    - [AdminNeededProxy](#hcore-AdminNeededProxy)
    - [AnswerAuthChallengeRequest](#hcore-AnswerAuthChallengeRequest)
    - [AnswerAuthChallengeRequest.ValuesEntry](#hcore-AnswerAuthChallengeRequest-ValuesEntry)
    - [AppControlRequest](#hcore-AppControlRequest)
    - [AppControlResponse](#hcore-AppControlResponse)
    - [AuthBrowser](#hcore-AuthBrowser)
    - [AuthBrowserResult](#hcore-AuthBrowserResult)
    - [AuthBrowserResult.CookiesEntry](#hcore-AuthBrowserResult-CookiesEntry)
    - [AuthBrowserResult.HeadersEntry](#hcore-AuthBrowserResult-HeadersEntry)
    - [AuthChallenge](#hcore-AuthChallenge)
    - [AuthChoice](#hcore-AuthChoice)
    - [AuthField](#hcore-AuthField)
    - [ChangeHiddifySettingsRequest](#hcore-ChangeHiddifySettingsRequest)
    - [CloseConnectionRequest](#hcore-CloseConnectionRequest)
    - [CloseRequest](#hcore-CloseRequest)
    - [ConfigEncryptRequest](#hcore-ConfigEncryptRequest)
    - [ConfigEncryptResponse](#hcore-ConfigEncryptResponse)
    - [ConfigInspectRequest](#hcore-ConfigInspectRequest)
    - [ConfigInspectResponse](#hcore-ConfigInspectResponse)
    - [Connection](#hcore-Connection)
    - [ConnectionList](#hcore-ConnectionList)
    - [ConnectionsRequest](#hcore-ConnectionsRequest)
    - [CoreInfoResponse](#hcore-CoreInfoResponse)
    - [CoreVersionResponse](#hcore-CoreVersionResponse)
    - [CrashReport](#hcore-CrashReport)
    - [CrashReportList](#hcore-CrashReportList)
    - [DeepSearchRequest](#hcore-DeepSearchRequest)
    - [DownloadFileProgress](#hcore-DownloadFileProgress)
    - [DownloadFileRequest](#hcore-DownloadFileRequest)
    - [EncodifyDecodeRequest](#hcore-EncodifyDecodeRequest)
    - [EncodifyDecodeResponse](#hcore-EncodifyDecodeResponse)
    - [EncodifyEncodeRequest](#hcore-EncodifyEncodeRequest)
    - [EncodifyEncodeResponse](#hcore-EncodifyEncodeResponse)
    - [EnsureAdminBgServiceEvent](#hcore-EnsureAdminBgServiceEvent)
    - [EnsureAdminBgServiceRequest](#hcore-EnsureAdminBgServiceRequest)
    - [EnsureAdminBgServiceRequest.ResourcesEntry](#hcore-EnsureAdminBgServiceRequest-ResourcesEntry)
    - [ExportDiagnosticsRequest](#hcore-ExportDiagnosticsRequest)
    - [ExportDiagnosticsRequest.ExtraFilesEntry](#hcore-ExportDiagnosticsRequest-ExtraFilesEntry)
    - [ExportDiagnosticsRequest.GenericFilesEntry](#hcore-ExportDiagnosticsRequest-GenericFilesEntry)
    - [ExportDiagnosticsResponse](#hcore-ExportDiagnosticsResponse)
    - [ExportLinksRequest](#hcore-ExportLinksRequest)
    - [ExportLinksResponse](#hcore-ExportLinksResponse)
    - [ExportedLink](#hcore-ExportedLink)
    - [FetchUrlRequest](#hcore-FetchUrlRequest)
    - [FetchUrlResponse](#hcore-FetchUrlResponse)
    - [FieldError](#hcore-FieldError)
    - [FilternetReportEvent](#hcore-FilternetReportEvent)
    - [FilternetReportRequest](#hcore-FilternetReportRequest)
    - [GenerateConfigRequest](#hcore-GenerateConfigRequest)
    - [GenerateConfigResponse](#hcore-GenerateConfigResponse)
    - [GenerateWarpConfigRequest](#hcore-GenerateWarpConfigRequest)
    - [HttpHeader](#hcore-HttpHeader)
    - [IpInfo](#hcore-IpInfo)
    - [IsAdminResponse](#hcore-IsAdminResponse)
    - [LANIPResponse](#hcore-LANIPResponse)
    - [LogMessage](#hcore-LogMessage)
    - [LogRequest](#hcore-LogRequest)
    - [NeedAdminBgServiceRequest](#hcore-NeedAdminBgServiceRequest)
    - [NeedAdminBgServiceResponse](#hcore-NeedAdminBgServiceResponse)
    - [NetworkCheckReport](#hcore-NetworkCheckReport)
    - [NetworkCheckResult](#hcore-NetworkCheckResult)
    - [NetworkCheckTarget](#hcore-NetworkCheckTarget)
    - [OutboundGroup](#hcore-OutboundGroup)
    - [OutboundGroupList](#hcore-OutboundGroupList)
    - [OutboundInfo](#hcore-OutboundInfo)
    - [PanelStatusResponse](#hcore-PanelStatusResponse)
    - [PanelStoreTraffic](#hcore-PanelStoreTraffic)
    - [PanelTraffic](#hcore-PanelTraffic)
    - [PanelUser](#hcore-PanelUser)
    - [PanelUserID](#hcore-PanelUserID)
    - [PanelUserList](#hcore-PanelUserList)
    - [ParseRequest](#hcore-ParseRequest)
    - [ParseResponse](#hcore-ParseResponse)
    - [RouteTestDnsRule](#hcore-RouteTestDnsRule)
    - [RouteTestDnsServer](#hcore-RouteTestDnsServer)
    - [RouteTestRequest](#hcore-RouteTestRequest)
    - [RouteTestResponse](#hcore-RouteTestResponse)
    - [SelectOutboundRequest](#hcore-SelectOutboundRequest)
    - [ServerUpgrade](#hcore-ServerUpgrade)
    - [ServiceCheckAddress](#hcore-ServiceCheckAddress)
    - [ServiceCheckReport](#hcore-ServiceCheckReport)
    - [ServiceCheckRequest](#hcore-ServiceCheckRequest)
    - [ServiceCheckResult](#hcore-ServiceCheckResult)
    - [ServiceCheckStep](#hcore-ServiceCheckStep)
    - [SetSystemProxyEnabledRequest](#hcore-SetSystemProxyEnabledRequest)
    - [SetupRequest](#hcore-SetupRequest)
    - [SignInProxyInfo](#hcore-SignInProxyInfo)
    - [SignInProxyRequest](#hcore-SignInProxyRequest)
    - [SkippedLink](#hcore-SkippedLink)
    - [SpeedTestRequest](#hcore-SpeedTestRequest)
    - [StartRequest](#hcore-StartRequest)
    - [StopRequest](#hcore-StopRequest)
    - [SystemInfo](#hcore-SystemInfo)
    - [SystemProxyStatus](#hcore-SystemProxyStatus)
    - [TagInProfileRequest](#hcore-TagInProfileRequest)
    - [TagInProfileResponse](#hcore-TagInProfileResponse)
    - [TransferCheck](#hcore-TransferCheck)
    - [UrlTestRequest](#hcore-UrlTestRequest)
    - [WarpAccount](#hcore-WarpAccount)
    - [WarpGenerationResponse](#hcore-WarpGenerationResponse)
    - [WarpWireguardConfig](#hcore-WarpWireguardConfig)
  
    - [AdminBgServiceDecision](#hcore-AdminBgServiceDecision)
    - [AdminPreference](#hcore-AdminPreference)
    - [CoreStates](#hcore-CoreStates)
    - [EncodifyStatus](#hcore-EncodifyStatus)
    - [EnsureAdminBgServiceProgress](#hcore-EnsureAdminBgServiceProgress)
    - [FetchUrlError](#hcore-FetchUrlError)
    - [LogLevel](#hcore-LogLevel)
    - [LogType](#hcore-LogType)
    - [MessageType](#hcore-MessageType)
    - [NetworkCheckId](#hcore-NetworkCheckId)
    - [NetworkCheckStatus](#hcore-NetworkCheckStatus)
    - [NetworkSuggestion](#hcore-NetworkSuggestion)
    - [Protection](#hcore-Protection)
    - [ServiceCategory](#hcore-ServiceCategory)
    - [ServiceStatus](#hcore-ServiceStatus)
    - [SetupMode](#hcore-SetupMode)
    - [Status](#hcore-Status)
  
- [v2/hcore/hcore_service.proto](#v2_hcore_hcore_service-proto)
    - [Core](#hcore-Core)
  
- [v2/hcore/adminbgservice/admin_bg.proto](#v2_hcore_adminbgservice_admin_bg-proto)
    - [AdminBgResponse](#adminbgservice-AdminBgResponse)
    - [AdminBgStartRequest](#adminbgservice-AdminBgStartRequest)
    - [AdminBgStartRequest.ResourcesEntry](#adminbgservice-AdminBgStartRequest-ResourcesEntry)
    - [AdminBgStopRequest](#adminbgservice-AdminBgStopRequest)
  
- [v2/hcore/adminbgservice/admin_bg_service.proto](#v2_hcore_adminbgservice_admin_bg_service-proto)
    - [HiddifyAdminBG](#adminbgservice-HiddifyAdminBG)
  
- [v2/hello/hello.proto](#v2_hello_hello-proto)
    - [HelloRequest](#hello-HelloRequest)
    - [HelloResponse](#hello-HelloResponse)
  
- [v2/hello/hello_service.proto](#v2_hello_hello_service-proto)
    - [Hello](#hello-Hello)
  
- [v2/hiddifyoptions/hiddify_options.proto](#v2_hiddifyoptions_hiddify_options-proto)
    - [DNSOptions](#hiddifyoptions-DNSOptions)
    - [HiddifyOptions](#hiddifyoptions-HiddifyOptions)
    - [InboundOptions](#hiddifyoptions-InboundOptions)
    - [IntRange](#hiddifyoptions-IntRange)
    - [MuxOptions](#hiddifyoptions-MuxOptions)
    - [RouteOptions](#hiddifyoptions-RouteOptions)
    - [Rule](#hiddifyoptions-Rule)
    - [TLSTricks](#hiddifyoptions-TLSTricks)
    - [URLTestOptions](#hiddifyoptions-URLTestOptions)
    - [WarpAccount](#hiddifyoptions-WarpAccount)
    - [WarpOptions](#hiddifyoptions-WarpOptions)
    - [WarpWireguardConfig](#hiddifyoptions-WarpWireguardConfig)
  
    - [DomainStrategy](#hiddifyoptions-DomainStrategy)
  
- [extension/extension.proto](#extension_extension-proto)
    - [EditExtensionRequest](#extension-EditExtensionRequest)
    - [ExtensionActionResult](#extension-ExtensionActionResult)
    - [ExtensionList](#extension-ExtensionList)
    - [ExtensionMsg](#extension-ExtensionMsg)
    - [ExtensionRequest](#extension-ExtensionRequest)
    - [ExtensionRequest.DataEntry](#extension-ExtensionRequest-DataEntry)
    - [ExtensionResponse](#extension-ExtensionResponse)
    - [SendExtensionDataRequest](#extension-SendExtensionDataRequest)
    - [SendExtensionDataRequest.DataEntry](#extension-SendExtensionDataRequest-DataEntry)
  
    - [ExtensionResponseType](#extension-ExtensionResponseType)
  
- [extension/extension_service.proto](#extension_extension_service-proto)
    - [ExtensionHostService](#extension-ExtensionHostService)
  
- [Scalar Value Types](#scalar-value-types)



<a name="v2_hcommon_common-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hcommon/common.proto



<a name="hcommon-Empty"></a>

### Empty







<a name="hcommon-Response"></a>

### Response



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| code | [ResponseCode](#hcommon-ResponseCode) |  |  |
| message | [string](#string) |  |  |





 


<a name="hcommon-ResponseCode"></a>

### ResponseCode


| Name | Number | Description |
| ---- | ------ | ----------- |
| OK | 0 |  |
| FAILED | 1 |  |
| AUTH_NEED | 2 |  |


 

 

 



<a name="v2_profile_profile_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/profile/profile_service.proto



<a name="profile-AddProfileRequest"></a>

### AddProfileRequest
AddProfileRequest is the request message for adding a profile
via URL or content.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  | The URL of the profile to add. |
| content | [string](#string) |  | The profile content to add (used if &#39;url&#39; is empty). |
| name | [string](#string) |  | The optional name of the profile. |
| mark_as_active | [bool](#bool) |  | Whether to mark the profile as active. |






<a name="profile-MultiProfilesResponse"></a>

### MultiProfilesResponse
MultiProfilesResponse is the response message for fetching multi profiles.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| profiles | [ProfileEntity](#profile-ProfileEntity) | repeated | A list of profile entities. |
| response_code | [hcommon.ResponseCode](#hcommon-ResponseCode) |  | The response code indicating success or failure. |
| message | [string](#string) |  | A message indicating the result or error, if any. |






<a name="profile-ProfileRequest"></a>

### ProfileRequest
ProfileRequest is the request message for fetching or identifying
a profile by ID, name, or URL.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | The ID of the profile to fetch (Fastest and recommended). |
| name | [string](#string) |  | The name of the profile to fetch (if both &#39;id&#39; and &#39;url&#39; are empty). |
| url | [string](#string) |  | The URL of the profile to fetch (if both &#39;id&#39; and &#39;name&#39; are empty). |






<a name="profile-ProfileResponse"></a>

### ProfileResponse
ProfileResponse is the response message for profile service operations.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| profile | [ProfileEntity](#profile-ProfileEntity) |  | The profile entity, populated in successful operations. |
| response_code | [hcommon.ResponseCode](#hcommon-ResponseCode) |  | The response code indicating success or failure. |
| message | [string](#string) |  | A message indicating the result or error, if any. |





 

 

 


<a name="profile-ProfileService"></a>

### ProfileService
ProfileService defines the RPC methods available for managing profiles.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetProfile | [ProfileRequest](#profile-ProfileRequest) | [ProfileResponse](#profile-ProfileResponse) | GetProfile fetches a profile by ID, name, or URL. |
| UpdateProfile | [ProfileEntity](#profile-ProfileEntity) | [ProfileResponse](#profile-ProfileResponse) | UpdateProfile updates an existing profile. |
| GetAllProfiles | [.hcommon.Empty](#hcommon-Empty) | [MultiProfilesResponse](#profile-MultiProfilesResponse) | GetAllProfiles fetches all profiles. |
| GetActiveProfile | [.hcommon.Empty](#hcommon-Empty) | [ProfileResponse](#profile-ProfileResponse) | GetActiveProfile retrieves the currently active profile. |
| SetActiveProfile | [ProfileRequest](#profile-ProfileRequest) | [.hcommon.Response](#hcommon-Response) | SetActiveProfile sets a profile as active, identified by ID, name, or URL. |
| AddProfile | [AddProfileRequest](#profile-AddProfileRequest) | [ProfileResponse](#profile-ProfileResponse) | AddProfile adds a new profile using either a URL or the raw profile content. |
| DeleteProfile | [ProfileRequest](#profile-ProfileRequest) | [.hcommon.Response](#hcommon-Response) | DeleteProfile deletes a profile identified by ID, name, or URL. |

 



<a name="v2_profile_profile-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/profile/profile.proto



<a name="profile-ProfileEntity"></a>

### ProfileEntity
ProfileEntity defines a profile entity.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Unique identifier for the profile. |
| name | [string](#string) |  | bool active = 2; // Indicates if the profile is active.

Name of the profile. |
| url | [string](#string) |  | URL associated with the profile. |
| last_update | [int64](#int64) |  | Last update time in milliseconds of the profile. |
| options | [ProfileOptions](#profile-ProfileOptions) |  | Options associated with the profile. |
| sub_info | [SubscriptionInfo](#profile-SubscriptionInfo) |  | Subscription-related information. |
| override_hiddify_options | [hiddifyoptions.HiddifyOptions](#hiddifyoptions-HiddifyOptions) |  | Override Hiddify options. |






<a name="profile-ProfileOptions"></a>

### ProfileOptions
ProfileOptions defines options for a profile.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| update_interval | [int64](#int64) |  | Update interval in milliseconds. |






<a name="profile-SubscriptionInfo"></a>

### SubscriptionInfo
SubscriptionInfo defines subscription-related information.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| upload | [int64](#int64) |  | Upload speed in bytes. |
| download | [int64](#int64) |  | Download speed in bytes. |
| total | [int64](#int64) |  | Total data in bytes. |
| expire | [int64](#int64) |  | Expiration time in milliseconds of the subscription. |
| web_page_url | [string](#string) |  | URL for the web page. |
| support_url | [string](#string) |  | URL for support. |





 

 

 

 



<a name="v2_config_route_rule-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/config/route_rule.proto



<a name="config-RouteRule"></a>

### RouteRule



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rules | [Rule](#config-Rule) | repeated |  |






<a name="config-Rule"></a>

### Rule



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| list_order | [uint32](#uint32) |  |  |
| enabled | [bool](#bool) |  |  |
| name | [string](#string) |  |  |
| outbound | [Outbound](#config-Outbound) |  |  |
| rule_sets | [string](#string) | repeated |  |
| package_names | [string](#string) | repeated |  |
| process_names | [string](#string) | repeated |  |
| process_paths | [string](#string) | repeated |  |
| network | [Network](#config-Network) |  |  |
| port_ranges | [string](#string) | repeated |  |
| source_port_ranges | [string](#string) | repeated |  |
| protocols | [Protocol](#config-Protocol) | repeated |  |
| ip_cidrs | [string](#string) | repeated |  |
| source_ip_cidrs | [string](#string) | repeated |  |
| domains | [string](#string) | repeated |  |
| domain_suffixes | [string](#string) | repeated |  |
| domain_keywords | [string](#string) | repeated |  |
| domain_regexes | [string](#string) | repeated |  |
| proxy_filter | [string](#string) |  | With the proxy outbound: a regular expression (RE2, case-insensitive) on the names of the profile&#39;s proxies, e.g. &#34;🇩🇪|germany&#34;. The rule&#39;s traffic goes to a group of the proxies whose name matches it: a selector beside the main one, shown with the filter as its name (its tag ends in &#34;§rule-N§&#34;), with its own auto and balance groups, where the user picks as in the main one. Rules with the same filter share it. Empty uses the main proxy. An invalid expression, no match or the extra security chain also uses the main proxy, unless strict-proxy-filter is on or proxy_dns is set: then the rule blocks its traffic, and its DNS rule, if it has one, returns REFUSED. A filter that matches most proxies (&#34;.&#34;) makes keep top keep the group&#39;s fastest too, so it keeps more. Without proxy_dns the rule&#39;s domains are resolved by the remote DNS, through the main proxy, as for any proxy rule. |
| proxy_dns | [string](#string) |  | An IP-based DNS server reached only through the filtered proxy, for example https://192.0.2.1:7443/dns-query. Requires a domain condition and fake DNS off. Network, protocol, port, IP, rule-set, process and package conditions are not supported. A setting that does not fit this is an error, and the core does not start. If the filter cannot be applied, block this rule and refuse its DNS queries. |





 


<a name="config-Network"></a>

### Network


| Name | Number | Description |
| ---- | ------ | ----------- |
| all | 0 |  |
| tcp | 1 |  |
| udp | 2 |  |



<a name="config-Outbound"></a>

### Outbound


| Name | Number | Description |
| ---- | ------ | ----------- |
| proxy | 0 |  |
| direct | 1 |  |
| direct_with_fragment | 2 |  |
| block | 3 |  |



<a name="config-Protocol"></a>

### Protocol


| Name | Number | Description |
| ---- | ------ | ----------- |
| tls | 0 |  |
| http | 1 |  |
| quic | 2 |  |
| stun | 3 |  |
| dns | 4 |  |
| bittorrent | 5 |  |


 

 

 



<a name="v2_ezytel_ezytel_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/ezytel/ezytel_service.proto


 

 

 


<a name="ezytel-Ezytel"></a>

### Ezytel
Ezytel exposes the Telegram public-channel viewer originally shipped as
the ezytel.zip PHP app. Traffic to t.me is routed through Google&#39;s
translate.goog domain front so it reaches users behind GFW-style filters.

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| GetChannelInfo | [ChannelInfoRequest](#ezytel-ChannelInfoRequest) | [ChannelInfo](#ezytel-ChannelInfo) |  |
| GetChannelMessages | [ChannelMessagesRequest](#ezytel-ChannelMessagesRequest) | [ChannelMessagesResponse](#ezytel-ChannelMessagesResponse) |  |
| ProxyImage | [ProxyImageRequest](#ezytel-ProxyImageRequest) | [ProxyImageResponse](#ezytel-ProxyImageResponse) |  |
| ParseChannels | [ParseChannelsRequest](#ezytel-ParseChannelsRequest) | [ParseChannelsResponse](#ezytel-ParseChannelsResponse) |  |

 



<a name="v2_ezytel_ezytel-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/ezytel/ezytel.proto



<a name="ezytel-ChannelInfo"></a>

### ChannelInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| description | [string](#string) |  | Plain-text preview of the most recent post, or &#34;فایل&#34; if it is a media post. |
| avatar_path | [string](#string) |  | By default this is a &#34;data:image/jpeg;base64,…&#34; URI ready for &lt;img src&gt;. When the request set disable_inline_images=true it is the legacy &#34;cache/&lt;md5&gt;.jpg&#34; file path relative to GetCacheDir(). Empty if the avatar could not be fetched. |
| date | [int64](#int64) |  | Unix epoch seconds of the most recent post. |
| date_str | [string](#string) |  | Persian-calendar formatted &#34;MM-DD HH:mm&#34; string for the most recent post. |
| newmsg | [string](#string) |  | Unread badge, e.g. &#34;&#43;12&#34; or &#34;&#43;99&#34; (capped). Empty when caught up. |
| last_post_id | [int64](#int64) |  | Last post id observed on the channel page (server-side cookie replacement). |
| ok | [bool](#bool) |  | True when the channel page was reachable and parsed; false if served from stale cache (newmsg is then forced to &#34;OFF&#34;). |






<a name="ezytel-ChannelInfoRequest"></a>

### ChannelInfoRequest
Request the metadata card of a Telegram public channel
(name, description preview, avatar, last-post timestamp, unread badge).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel_id | [string](#string) |  | Channel id, e.g. &#34;durov&#34; — without &#34;@&#34; or &#34;t.me/&#34;. |
| last_read | [int64](#int64) |  | Last post id the client has already read; used to compute the unread badge (newmsg). 0 means &#34;everything is unread&#34;. |
| disable_inline_images | [bool](#bool) |  | By default avatar_path in the response carries a &#34;data:image/jpeg;base64,…&#34; URI ready to drop into &lt;img src&gt;. Set this to true to opt out and receive the legacy &#34;cache/&lt;md5&gt;.jpg&#34; server-side file path instead. |






<a name="ezytel-ChannelMessagesRequest"></a>

### ChannelMessagesRequest
Request a slab of HTML for the channel timeline.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel_id | [string](#string) |  |  |
| before | [int64](#int64) |  | 0 = latest page; otherwise the &#34;before&#34; cursor returned by Telegram (the data-before attribute of messages_more_wrap). |
| disable_inline_images | [bool](#bool) |  | By default every image URL in the returned html and the channel_avatar field is a &#34;data:image/jpeg;base64,…&#34; URI ready to render. Set this to true to opt out: html and channel_avatar will both carry the legacy &#34;proxy.php?url=&lt;hex&gt;&#34; placeholder form, requiring per-image ProxyImage calls. |






<a name="ezytel-ChannelMessagesResponse"></a>

### ChannelMessagesResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| html | [string](#string) |  | Pre-rendered HTML fragment ready to be injected into .main_block. Dates have been converted to the Persian calendar. By default &lt;img src&gt; and background-image:url(...) carry inline &#34;data:image/jpeg;base64,…&#34; payloads; with disable_inline_images=true they carry &#34;proxy.php?url=&lt;hex&gt;&#34; placeholders. |
| channel_avatar | [string](#string) |  | Channel avatar embedded in the header (only set when before == 0). &#34;data:image/jpeg;base64,…&#34; by default, &#34;proxy.php?url=&lt;hex&gt;&#34; placeholder when disable_inline_images=true. |
| last_post_id | [int64](#int64) |  | Last post id seen on the page (mirrors the lastread_&lt;chid&gt; cookie). |






<a name="ezytel-ParseChannelsRequest"></a>

### ParseChannelsRequest
Parse the operator-supplied newline-separated channel list into the
normalised ids the other RPCs accept.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| raw | [string](#string) |  |  |






<a name="ezytel-ParseChannelsResponse"></a>

### ParseChannelsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| channel_ids | [string](#string) | repeated |  |






<a name="ezytel-ProxyImageRequest"></a>

### ProxyImageRequest
Fetch a Telegram-hosted image through the translate.goog domain front
and cache it locally. Mirrors proxy.php?url=&lt;hex&gt;.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| hex_url | [string](#string) |  | Hex-encoded source URL without the &#34;https://&#34; prefix, exactly as the PHP version expected (bin2hex of the host&#43;path). |






<a name="ezytel-ProxyImageResponse"></a>

### ProxyImageResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| data | [bytes](#bytes) |  |  |
| content_type | [string](#string) |  |  |
| cache_name | [string](#string) |  | Local cache filename (md5(url) &#43; &#34;.jpg&#34;) for clients that prefer to reload from disk instead of holding the bytes. |





 

 

 

 



<a name="v2_hcore_hcore-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hcore/hcore.proto



<a name="hcore-AdminNeededProxy"></a>

### AdminNeededProxy



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  |  |
| summary | [string](#string) |  |  |
| detail | [string](#string) |  |  |






<a name="hcore-AnswerAuthChallengeRequest"></a>

### AnswerAuthChallengeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | the proxy |
| id | [string](#string) |  | AuthChallenge.id |
| values | [AnswerAuthChallengeRequest.ValuesEntry](#hcore-AnswerAuthChallengeRequest-ValuesEntry) | repeated | for each field, by its key |
| browser | [AuthBrowserResult](#hcore-AuthBrowserResult) | optional | instead of values, for AuthChallenge.browser |






<a name="hcore-AnswerAuthChallengeRequest-ValuesEntry"></a>

### AnswerAuthChallengeRequest.ValuesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="hcore-AppControlRequest"></a>

### AppControlRequest
A command for the running app, from the command line (HiddifyCli app &lt;command&gt; [args]).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | set by the core, to match the reply |
| command | [string](#string) |  | status, connect, disconnect, toggle, profiles, profile &lt;name or id&gt;, proxies, proxy &lt;name&gt;, mode &lt;proxy|system-proxy|vpn&gt; |
| args | [string](#string) | repeated |  |






<a name="hcore-AppControlResponse"></a>

### AppControlResponse
The app&#39;s answer to an AppControlRequest.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | the request&#39;s id |
| ok | [bool](#bool) |  |  |
| message | [string](#string) |  | what to print, for a person |






<a name="hcore-AuthBrowser"></a>

### AuthBrowser
AuthBrowser is a web page the user signs in on, for a server with single sign-on (SAML). The app opens it
in a browser of its own, through SignInProxy, and answers with an AuthBrowserResult once the page reached
what the server waits for: one of callback_prefixes, cookies or headers is set.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  |  |
| callback_prefixes | [string](#string) | repeated | the page goes to an address that starts with one of these, which is final_url of the answer; nothing listens there |
| final_url | [string](#string) |  | with cookies: the page they are read on; empty: whichever page has all of them |
| cookies | [string](#string) | repeated | the names of the cookies to answer with, of final_url or else of url |
| early_cookies | [string](#string) | repeated | one of these, wherever the page is, is the whole answer: the sign-in failed |
| headers | [string](#string) | repeated | the response headers of a page to answer with, all of these |
| alternative_headers | [string](#string) | repeated | and at least one of these |






<a name="hcore-AuthBrowserResult"></a>

### AuthBrowserResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| final_url | [string](#string) |  | where the page ended: AuthBrowser.final_url, or the address of the callback; empty for headers and for an early cookie |
| cookies | [AuthBrowserResult.CookiesEntry](#hcore-AuthBrowserResult-CookiesEntry) | repeated |  |
| headers | [AuthBrowserResult.HeadersEntry](#hcore-AuthBrowserResult-HeadersEntry) | repeated |  |






<a name="hcore-AuthBrowserResult-CookiesEntry"></a>

### AuthBrowserResult.CookiesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="hcore-AuthBrowserResult-HeadersEntry"></a>

### AuthBrowserResult.HeadersEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="hcore-AuthChallenge"></a>

### AuthChallenge
AuthChallenge is a form a VPN server (OpenConnect, OpenVPN) shows during the login, such as one for
a one-time code. Its login stays open until it is answered or the server gives up. When error also
says &#34;authentication failed&#34; without &#34;dynamic challenge required&#34;, what it refused is the profile&#39;s
user name and password: those are corrected in the profile instead.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | of this form; the next one, after a wrong code too, has another |
| message | [string](#string) |  | the server&#39;s text; may be empty |
| error | [string](#string) |  | why it refused the answer before; empty for the first |
| fields | [AuthField](#hcore-AuthField) | repeated | none: the server only wants the user to go on |
| browser | [AuthBrowser](#hcore-AuthBrowser) | optional | the user signs in on a web page instead (SSO); there are no fields then |






<a name="hcore-AuthChoice"></a>

### AuthChoice



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| value | [string](#string) |  |  |
| label | [string](#string) |  | empty: show value |






<a name="hcore-AuthField"></a>

### AuthField



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  | of its value in AnswerAuthChallengeRequest.values |
| name | [string](#string) |  | the server&#39;s name of it |
| label | [string](#string) |  | the server&#39;s label; may be empty |
| kind | [string](#string) |  | text, password or select |
| value | [string](#string) |  | filled in already, or selected |
| options | [AuthChoice](#hcore-AuthChoice) | repeated | of a select |






<a name="hcore-ChangeHiddifySettingsRequest"></a>

### ChangeHiddifySettingsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| hiddify_settings_json | [string](#string) |  |  |






<a name="hcore-CloseConnectionRequest"></a>

### CloseConnectionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | the connection to close; empty with all |
| all | [bool](#bool) |  | close every connection |






<a name="hcore-CloseRequest"></a>

### CloseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| mode | [SetupMode](#hcore-SetupMode) |  |  |






<a name="hcore-ConfigEncryptRequest"></a>

### ConfigEncryptRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |
| mode | [string](#string) |  | fields (sensitive values of a sing-box JSON config) or full |
| password | [string](#string) |  | optional decryption password |
| public_key | [string](#string) |  | empty = this app&#39;s public key |






<a name="hcore-ConfigEncryptResponse"></a>

### ConfigEncryptResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  |  |
| error | [string](#string) |  |  |






<a name="hcore-ConfigInspectRequest"></a>

### ConfigInspectRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |






<a name="hcore-ConfigInspectResponse"></a>

### ConfigInspectResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| protection | [Protection](#hcore-Protection) |  |  |
| has_password | [bool](#bool) |  |  |
| can_open | [bool](#bool) |  | this build can run configs encrypted for the app |
| is_link | [bool](#bool) |  | a fully encrypted content that holds a subscription link |
| public_key | [string](#string) |  | the app public key to encrypt configs with |
| error | [string](#string) |  |  |






<a name="hcore-Connection"></a>

### Connection
A connection the core carries, as the route sees it. Sizes are in bytes.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| network | [string](#string) |  | tcp or udp |
| inbound | [string](#string) |  | the inbound&#39;s tag: tun-in, mixed-in |
| inbound_type | [string](#string) |  | tun, mixed |
| source | [string](#string) |  | ip:port of the program, as the inbound saw it |
| destination | [string](#string) |  | ip:port (or domain:port) the route dialed |
| host | [string](#string) |  | the domain: sniffed, mapped back from a fake IP, or the destination&#39;s; empty when only an address is known |
| protocol | [string](#string) |  | what the sniffer found: tls, http, quic, dns, bittorrent; empty when nothing |
| process | [string](#string) |  | the program: its path (Windows, Linux, macOS) or package name (Android); empty unless find-process is on |
| rule | [string](#string) |  | the route rule that chose the outbound, &#34;rule =&gt; action&#34;; empty when none matched and the final outbound took it |
| chain | [string](#string) | repeated | the outbound the route chose, then what each group in it selected, down to the one that dials |
| upload | [int64](#int64) |  |  |
| download | [int64](#int64) |  |  |
| upload_speed | [int64](#int64) |  | bytes per second since the previous list |
| download_speed | [int64](#int64) |  |  |
| started_at | [int64](#int64) |  | unix milliseconds |






<a name="hcore-ConnectionList"></a>

### ConnectionList
Every connection the core carries now, sent again at each interval.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| connections | [Connection](#hcore-Connection) | repeated |  |
| upload_total | [int64](#int64) |  | bytes, since the core started |
| download_total | [int64](#int64) |  |  |
| find_process | [bool](#bool) |  | whether the core looks for the program of each connection (find-process) |






<a name="hcore-ConnectionsRequest"></a>

### ConnectionsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| interval_ms | [int32](#int32) |  | how often the list comes; 1000 when 0, at least 500 |






<a name="hcore-CoreInfoResponse"></a>

### CoreInfoResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| core_state | [CoreStates](#hcore-CoreStates) |  |  |
| message_type | [MessageType](#hcore-MessageType) |  |  |
| message | [string](#string) |  |  |






<a name="hcore-CoreVersionResponse"></a>

### CoreVersionResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| version | [string](#string) |  | The release version set at build time (CODE_VERSION), &#34;unknown&#34; when not set. |
| commit | [string](#string) |  | The hiddify-core commit, 7 characters; &#34;-dirty&#34; when the tree had uncommitted changes. |






<a name="hcore-CrashReport"></a>

### CrashReport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | the report directory or file name |
| crashed_at | [string](#string) |  | RFC 3339 |
| source | [string](#string) |  | crash_reports, oom_reports, or the live file name |
| is_crash | [bool](#bool) |  | the content is a crash (panic, fatal error, signal), not other stderr output |






<a name="hcore-CrashReportList"></a>

### CrashReportList



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| reports | [CrashReport](#hcore-CrashReport) | repeated |  |






<a name="hcore-DeepSearchRequest"></a>

### DeepSearchRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | the proxy whose deep_search_available is set |






<a name="hcore-DownloadFileProgress"></a>

### DownloadFileProgress
The progress of a download; the last one has done set.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| received | [int64](#int64) |  |  |
| total | [int64](#int64) |  | the size the server announced; -1 when it gave none |
| done | [bool](#bool) |  |  |
| error | [FetchUrlError](#hcore-FetchUrlError) |  | with done: why no way gave the file (see FetchUrlResponse.error and error_detail) |
| error_detail | [string](#string) |  |  |
| status_code | [int32](#int32) |  | with done: the HTTP status of the answer used; the file is written only for a 2xx |
| via | [string](#string) |  | with done: how the file came, as FetchUrlResponse.via |






<a name="hcore-DownloadFileRequest"></a>

### DownloadFileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  | http or https |
| path | [string](#string) |  | Where the file is written, its folder made if needed; a file there is replaced once the whole new one came. What came of a download that broke is kept in path &#43; &#34;.part&#34; and continued. |
| user_agent | [string](#string) |  |  |
| github_proxy | [string](#string) |  | as in FetchUrlRequest |
| proxy | [string](#string) |  | as in FetchUrlRequest |
| vpn | [bool](#bool) |  | as in FetchUrlRequest |






<a name="hcore-EncodifyDecodeRequest"></a>

### EncodifyDecodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| text | [string](#string) |  |  |
| secrets | [string](#string) | repeated | tried in order on a locked text, for example the HWID, then a password |






<a name="hcore-EncodifyDecodeResponse"></a>

### EncodifyDecodeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status | [EncodifyStatus](#hcore-EncodifyStatus) |  |  |
| content | [bytes](#bytes) |  |  |
| method | [string](#string) |  |  |
| lang | [string](#string) |  |  |
| locked | [bool](#bool) |  |  |






<a name="hcore-EncodifyEncodeRequest"></a>

### EncodifyEncodeRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |
| method | [string](#string) |  | letters, mini, compact, sentence, stealth or zwc; empty = letters |
| lang | [string](#string) |  | fa or en; empty = fa |
| secret | [string](#string) |  | a light password, or the recipient&#39;s HWID; empty = no lock |
| carrier | [string](#string) |  | cover text for stealth and zwc |






<a name="hcore-EncodifyEncodeResponse"></a>

### EncodifyEncodeResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| text | [string](#string) |  |  |
| error | [string](#string) |  |  |






<a name="hcore-EnsureAdminBgServiceEvent"></a>

### EnsureAdminBgServiceEvent



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| progress | [EnsureAdminBgServiceProgress](#hcore-EnsureAdminBgServiceProgress) |  |  |
| message | [string](#string) |  |  |
| service_port | [uint32](#uint32) |  |  |






<a name="hcore-EnsureAdminBgServiceRequest"></a>

### EnsureAdminBgServiceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| config_content | [string](#string) |  |  |
| config_name | [string](#string) |  |  |
| settings_json | [string](#string) |  |  |
| resources | [EnsureAdminBgServiceRequest.ResourcesEntry](#hcore-EnsureAdminBgServiceRequest-ResourcesEntry) | repeated |  |
| disable_memory_limit | [bool](#bool) |  |  |
| owner_pid | [int32](#int32) |  |  |
| cli_path | [string](#string) |  | Absolute path to this app&#39;s HiddifyCli / HiddifyCli.exe (used for elevate install). |
| owner_user | [string](#string) |  |  |
| proxy_only | [bool](#bool) |  | Runs the engine without its TUN: a proxy mode whose profile needs administrator rights. |






<a name="hcore-EnsureAdminBgServiceRequest-ResourcesEntry"></a>

### EnsureAdminBgServiceRequest.ResourcesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [bytes](#bytes) |  |  |






<a name="hcore-ExportDiagnosticsRequest"></a>

### ExportDiagnosticsRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| destination_path | [string](#string) |  | where to write the zip; empty is a file in the temp directory |
| extra_files | [ExportDiagnosticsRequest.ExtraFilesEntry](#hcore-ExportDiagnosticsRequest-ExtraFilesEntry) | repeated | more files for the zip&#39;s sensitive part, by name (the app&#39;s logs, another core&#39;s dump) |
| inline | [bool](#bool) |  | also return the zip&#39;s bytes |
| unencrypted | [bool](#bool) |  | leave the sensitive part (config, logs, crashes, extra files) in the clear: for the user to look at, or for a zip that goes inside another core&#39;s report, which encrypts it |
| generic_files | [ExportDiagnosticsRequest.GenericFilesEntry](#hcore-ExportDiagnosticsRequest-GenericFilesEntry) | repeated | more files for the zip that are not sensitive, kept readable outside the encrypted part (the app&#39;s own exceptions with their stack traces) |






<a name="hcore-ExportDiagnosticsRequest-ExtraFilesEntry"></a>

### ExportDiagnosticsRequest.ExtraFilesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [bytes](#bytes) |  |  |






<a name="hcore-ExportDiagnosticsRequest-GenericFilesEntry"></a>

### ExportDiagnosticsRequest.GenericFilesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [bytes](#bytes) |  |  |






<a name="hcore-ExportDiagnosticsResponse"></a>

### ExportDiagnosticsResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| path | [string](#string) |  |  |
| content | [bytes](#bytes) |  |  |
| encrypted | [bool](#bool) |  | the sensitive part is sensitive.encrypted.age, encrypted to the build&#39;s diagnostics key; false when it was asked unencrypted or the build has no key |






<a name="hcore-ExportLinksRequest"></a>

### ExportLinksRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [bytes](#bytes) |  |  |






<a name="hcore-ExportLinksResponse"></a>

### ExportLinksResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| links | [ExportedLink](#hcore-ExportedLink) | repeated |  |
| skipped | [SkippedLink](#hcore-SkippedLink) | repeated | the proxies that have no link; the first 200 when there are more |
| skipped_links | [int32](#int32) |  | how many they are |
| error | [string](#string) |  | why the config could not be read; empty when it was |






<a name="hcore-ExportedLink"></a>

### ExportedLink
A proxy as a share link, or as a chain of them (&#34;link -&gt; hop&#34;).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |
| link | [string](#string) |  |  |
| lost | [string](#string) | repeated | the options that are not the same when the link is read again, such as &#34;tls.min_version&#34; |






<a name="hcore-FetchUrlRequest"></a>

### FetchUrlRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  | http or https |
| user_agent | [string](#string) |  | Sent as is: servers pick the format of a subscription by it. |
| timeout_ms | [int32](#int32) |  | For the whole download, redirects included; 0 for the default (30 s). |
| headers | [HttpHeader](#hcore-HttpHeader) | repeated | Sent with the request as they are, such as the device id (x-hwid) a panel limits devices by. |
| github_proxy | [string](#string) |  | A GitHub proxy (a mirror that takes the whole GitHub URL after its own address, https://mirror.example/https://raw.githubusercontent.com/...); empty for none. The last way for a URL on GitHub, see FetchUrl. |
| proxy | [string](#string) |  | The running connection&#39;s local SOCKS5 port, socks5://user:password@127.0.0.1:port (the user info only when the port asks for it); empty when not connected. The first way when given: the download goes where the user&#39;s other apps go, and the name is looked up by the connection, not by this device. Proxy and system proxy mode; in VPN mode, vpn instead. |
| vpn | [bool](#bool) |  | The running connection is a VPN of this device; false when not connected. The first way then goes through it without a local port: through its engine when that runs in this process (Android, which leaves the app out of its own VPN), else directly, the VPN carrying the connection, with the name looked up by a DNS query sent into the VPN (the connection&#39;s DNS, not the device&#39;s). |
| other_user_agents | [string](#string) | repeated | For a subscription: other clients to ask as when the answer to user_agent has fewer than 3 usable proxies, none, or is refused (4xx, but 401, 407 and 429). The answer with the most usable proxies is returned, that of user_agent on a tie. Empty to ask as user_agent only. |
| trusted_key | [string](#string) |  | SHA-256 (hex) of the public key the user trusts for this URL: a server with that key is taken whatever its certificate says, and no other. Empty: the certificate must be valid. |






<a name="hcore-FetchUrlResponse"></a>

### FetchUrlResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| status_code | [int32](#int32) |  | 0 when there is an error |
| headers | [HttpHeader](#hcore-HttpHeader) | repeated | One entry per value: a header sent twice comes twice. |
| body | [bytes](#bytes) |  |  |
| error | [FetchUrlError](#hcore-FetchUrlError) |  |  |
| error_detail | [string](#string) |  | the error in technical words, without the URL (it carries the user&#39;s token) |
| via | [string](#string) |  | How the body came: &#34;direct&#34;, &#34;fragment&#34; (directly, with the TLS ClientHello fragmented), &#34;jsdelivr&#34; or &#34;github-proxy&#34;; empty on an error. After more than one way, the error is that of the direct download and error_detail tells every way tried. |
| certificate_key | [string](#string) |  | With FETCH_URL_ERROR_CERTIFICATE, the SHA-256 (hex) of the public key of a server whose certificate is self-signed: what trusted_key takes once the user trusts it. Empty for a certificate that is wrong in another way. |






<a name="hcore-FieldError"></a>

### FieldError
FieldError is a field of a proxy&#39;s link that could not be read and is not used.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | as the link has it: fm, dialMode, extra, fm quicParams.congestion, ... |
| reason | [string](#string) |  | why, in English, without its value |






<a name="hcore-FilternetReportEvent"></a>

### FilternetReportEvent
The progress of FilternetReport; the last one has done and the report.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| stage | [string](#string) |  | region, probes, speedtest, analyze, done |
| percent | [int32](#int32) |  | 0 to 100 |
| detail | [string](#string) |  | in technical English: what runs now |
| done | [bool](#bool) |  |  |
| html | [bytes](#bytes) |  | with done: the whole report, one offline HTML page |






<a name="hcore-FilternetReportRequest"></a>

### FilternetReportRequest
What FilternetReport measures and how it writes the report.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| lang | [string](#string) |  | the report&#39;s first language: fa or en (it has both and a switch) |
| region | [string](#string) |  | the probes and speed test servers of a region: ir, cn, ru or global; another is global |
| quick | [bool](#bool) |  | a shorter speed test and no cloud provider checks |






<a name="hcore-GenerateConfigRequest"></a>

### GenerateConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| path | [string](#string) |  |  |
| temp_path | [string](#string) |  |  |
| debug | [bool](#bool) |  |  |






<a name="hcore-GenerateConfigResponse"></a>

### GenerateConfigResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| config_content | [string](#string) |  |  |






<a name="hcore-GenerateWarpConfigRequest"></a>

### GenerateWarpConfigRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| license_key | [string](#string) |  |  |
| account_id | [string](#string) |  |  |
| access_token | [string](#string) |  |  |






<a name="hcore-HttpHeader"></a>

### HttpHeader



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | lower case |
| value | [string](#string) |  |  |






<a name="hcore-IpInfo"></a>

### IpInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| ip | [string](#string) |  | The IP address. |
| country_code | [string](#string) |  | The country code. |
| region | [string](#string) |  | The region (optional). |
| city | [string](#string) |  | The city (optional). |
| asn | [int32](#int32) |  | The Autonomous System Number (optional). |
| org | [string](#string) |  | The organization (optional). |
| latitude | [double](#double) |  | The latitude (optional). |
| longitude | [double](#double) |  | The longitude (optional). |
| postal_code | [string](#string) |  | The postal code (optional). |
| from_cache | [bool](#bool) |  | Of a previous run, not looked up in this one yet; it may have changed. |






<a name="hcore-IsAdminResponse"></a>

### IsAdminResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| is_admin | [bool](#bool) |  | True when the core process runs as Administrator (Windows) or root (Unix). |






<a name="hcore-LANIPResponse"></a>

### LANIPResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| ip | [string](#string) |  |  |






<a name="hcore-LogMessage"></a>

### LogMessage



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [LogLevel](#hcore-LogLevel) |  |  |
| type | [LogType](#hcore-LogType) |  |  |
| message | [string](#string) |  |  |
| time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="hcore-LogRequest"></a>

### LogRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| level | [LogLevel](#hcore-LogLevel) |  |  |






<a name="hcore-NeedAdminBgServiceRequest"></a>

### NeedAdminBgServiceRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| service_mode | [string](#string) |  | proxy | system-proxy | vpn |
| hiddify_settings_json | [string](#string) |  |  |
| admin_preference | [AdminPreference](#hcore-AdminPreference) |  |  |
| privilege_error_remembered | [bool](#bool) |  | True after an in-process start failed with a privilege error. |






<a name="hcore-NeedAdminBgServiceResponse"></a>

### NeedAdminBgServiceResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| decision | [AdminBgServiceDecision](#hcore-AdminBgServiceDecision) |  |  |
| admin_needed_proxies | [AdminNeededProxy](#hcore-AdminNeededProxy) | repeated |  |






<a name="hcore-NetworkCheckReport"></a>

### NetworkCheckReport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| results | [NetworkCheckResult](#hcore-NetworkCheckResult) | repeated | every check, in a fixed order, checking until it answers |
| done | [bool](#bool) |  |  |
| suggestion | [NetworkSuggestion](#hcore-NetworkSuggestion) |  | UNKNOWN until done |






<a name="hcore-NetworkCheckResult"></a>

### NetworkCheckResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [NetworkCheckId](#hcore-NetworkCheckId) |  |  |
| status | [NetworkCheckStatus](#hcore-NetworkCheckStatus) |  |  |
| targets | [NetworkCheckTarget](#hcore-NetworkCheckTarget) | repeated |  |






<a name="hcore-NetworkCheckTarget"></a>

### NetworkCheckTarget
One server a check tried.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  | www.google.com, 1.1.1.1 |
| status | [NetworkCheckStatus](#hcore-NetworkCheckStatus) |  | OK, PARTIAL (it answered in a wrong way) or FAILED; CHECKING until it answers |
| duration_ms | [int64](#int64) |  |  |
| detail | [string](#string) |  | in technical English: the error, or what was wrong with the answer |






<a name="hcore-OutboundGroup"></a>

### OutboundGroup



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  |  |
| type | [string](#string) |  |  |
| selected | [string](#string) |  |  |
| selectable | [bool](#bool) |  |  |
| Is_expand | [bool](#bool) |  |  |
| items | [OutboundInfo](#hcore-OutboundInfo) | repeated |  |
| keep_top_picking | [bool](#bool) |  | keep top still goes through the proxies: which of them stay in use is not settled |
| in_use | [string](#string) | repeated | full list only (OutboundsInfo): the tags of the members that carry its connections now: one, or the few a balancer spreads them over; empty when it chooses among all its members for each connection |






<a name="hcore-OutboundGroupList"></a>

### OutboundGroupList



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| items | [OutboundGroup](#hcore-OutboundGroup) | repeated |  |
| chain_hop | [OutboundInfo](#hcore-OutboundInfo) | optional | main list only: the extra security / unblocker hop the traffic goes through now |
| detours | [OutboundInfo](#hcore-OutboundInfo) | repeated | main list only: the proxies that items and chain_hop go through (their detours) and that are not among them: one may wait for the user too |






<a name="hcore-OutboundInfo"></a>

### OutboundInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  |  |
| type | [string](#string) |  |  |
| url_test_time | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| url_test_delay | [int32](#int32) |  |  |
| ipinfo | [IpInfo](#hcore-IpInfo) | optional |  |
| is_selected | [bool](#bool) |  |  |
| is_group | [bool](#bool) |  |  |
| group_selected_tag | [string](#string) | optional |  |
| group_selected_tag_display | [string](#string) | optional |  |
| is_secure | [bool](#bool) |  | something encrypts its traffic and checks the server: its own encryption, verified or pinned TLS, or REALITY; a group is secure |
| is_visible | [bool](#bool) |  |  |
| port | [uint32](#uint32) |  |  |
| host | [string](#string) |  |  |
| tag_display | [string](#string) |  |  |
| upload | [int64](#int64) |  |  |
| download | [int64](#int64) |  |  |
| detour | [string](#string) |  |  |
| status | [Status](#hcore-Status) |  | ready / connecting / registering / … (outbound or endpoint) |
| upload_speed | [int64](#int64) |  | bytes a second the last upload test reached; 0 untested, -1 failed |
| upload_testing | [bool](#bool) |  | an upload test runs through it now |
| download_speed | [int64](#int64) |  | bytes a second the last download test reached; 0 untested, -1 failed |
| download_testing | [bool](#bool) |  | a download test runs through it now |
| upload_speed_cached | [bool](#bool) |  | upload_speed is from an earlier run, kept until a new test |
| download_speed_cached | [bool](#bool) |  | download_speed is from an earlier run, kept until a new test |
| error | [string](#string) |  | why it failed: the error of its last URL test, or why it is not ready (WARP, MASQUE); empty when it works or does not say |
| sort_delay | [int32](#int32) |  | what to sort by: url_test_delay, or the delay cached from the previous run, which is not shown; 0 untested |
| resting | [bool](#bool) |  | keep top left it at rest: not loaded, not tested and not used, until it is selected, tested by its tag or pinned |
| insecure_reason | [string](#string) |  | why is_secure is false: plaintext, no_cipher, weak_cipher or tls_insecure (sing-box C.Insecure*); empty for a secure proxy or a group |
| deep_search_available | [bool](#bool) |  | its search for a way through (WARP endpoint, Psiphon CDN edge) found nothing in its time; StartDeepSearch searches on, for hours maybe |
| needs_upgrade | [ServerUpgrade](#hcore-ServerUpgrade) | repeated | the compatibility paths it takes whose warning has started: its server needs an upgrade before they are removed |
| last_use | [int64](#int64) |  | when the user last picked it in a selector (SelectOutbound), in this run or an earlier one, in Unix milliseconds; 0 never. Kept by what it connects to, like its speeds, until ClearUsedMarks; a group never has one |
| server_ipinfo | [IpInfo](#hcore-IpInfo) | optional | where its server is, the address it connects to: its entry; ipinfo is its exit. Unset until looked up, and for a group or a proxy without a single server |
| upload_queued | [bool](#bool) |  | an upload test of it waits for its turn: for a free slot (a few run at once) or for its download test to end; upload_testing once it runs |
| download_queued | [bool](#bool) |  | a download test of it waits for its turn, as upload_queued |
| auth_challenge | [AuthChallenge](#hcore-AuthChallenge) | optional | its VPN server waits for more than the user name and password: the app asks the user and answers with AnswerAuthChallenge |
| transfer_check | [TransferCheck](#hcore-TransferCheck) | optional | what the automatic transfer check (setting transfer-check, or the goal speed) last told of it, in this run; unset when it was not checked, which is so for all but the fastest few, and for a group |
| field_errors | [FieldError](#hcore-FieldError) | repeated | the fields of its link that could not be read: it runs without them; told also while it works |






<a name="hcore-PanelStatusResponse"></a>

### PanelStatusResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| traffic | [PanelTraffic](#hcore-PanelTraffic) | repeated |  |
| addresses | [string](#string) | repeated | This device&#39;s addresses on its local networks, what a client connects to. |
| page_key | [string](#string) |  | SHA-256 of the public key the share pages are served with, in hex. The app of a user shows it when it asks to trust the page, and this one shows it to compare. |
| public_addresses | [string](#string) | repeated | This device&#39;s own public addresses: where users can reach it from the internet with no port forwarding. |
| ikev2_available | [bool](#bool) |  | This core can open the IKEv2 ports (500 and 4500). |
| page_error | [string](#string) |  | Why the share pages are not served although the connection runs, such as a port that another program has, with that port and a free one (0 for none); empty for no problem. |
| page_port | [uint32](#uint32) |  |  |
| free_page_port | [uint32](#uint32) |  |  |
| store | [string](#string) |  | Names the store the traffic was counted in, for PanelMergeTraffic. |






<a name="hcore-PanelStoreTraffic"></a>

### PanelStoreTraffic
The users&#39; traffic as one core&#39;s store has it; only id, upload and download of each are set.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| store | [string](#string) |  |  |
| traffic | [PanelTraffic](#hcore-PanelTraffic) | repeated |  |






<a name="hcore-PanelTraffic"></a>

### PanelTraffic



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| upload | [int64](#int64) |  | bytes the user sent |
| download | [int64](#int64) |  | bytes the user received |
| page | [string](#string) |  | The address of the user&#39;s share page on the local network, what its QR code carries; empty while none is served. It is a secret: the page shows the password. |
| internet_page | [string](#string) |  | The same page for the internet; empty when the users may not come from there. |






<a name="hcore-PanelUser"></a>

### PanelUser
The small panel: proxy servers on the local network with their own users (HiddifyOptions.panel).


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | empty for a new user |
| name | [string](#string) |  |  |
| password | [string](#string) |  |  |






<a name="hcore-PanelUserID"></a>

### PanelUserID



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |






<a name="hcore-PanelUserList"></a>

### PanelUserList



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| users | [PanelUser](#hcore-PanelUser) | repeated |  |
| keys | [string](#string) |  | The keys their links are made of (HiddifyOptions.panel.keys), for the engine to serve the same links as this core would. As secret as the passwords. |






<a name="hcore-ParseRequest"></a>

### ParseRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| content | [string](#string) |  |  |
| config_path | [string](#string) |  |  |
| temp_path | [string](#string) |  |  |
| debug | [bool](#bool) |  |  |
| hwid | [string](#string) |  | This device&#39;s HWID: an encodify text locked for this device opens with it. |
| password | [string](#string) |  | A password for an encodify text locked with one; with unlock, the decryption password of an encrypted config. |
| unlock | [bool](#bool) |  | Turn an encrypted config into a plain one: it opens only with its decryption password. |






<a name="hcore-ParseResponse"></a>

### ParseResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| response_code | [hcommon.ResponseCode](#hcommon-ResponseCode) |  |  |
| content | [string](#string) |  | the stored config; empty for PROTECTION_FULL |
| message | [string](#string) |  |  |
| protection | [Protection](#hcore-Protection) |  |  |
| has_password | [bool](#bool) |  | the config has a decryption password, so it can be unlocked |
| need_password | [bool](#bool) |  | the content is locked (an encodify password, or a wrong decryption password for unlock) |
| skipped_links | [int32](#int32) |  | how many links of the content could not be read and are not in the config, and why the first of them; the reason holds no part of the link |
| skipped_reason | [string](#string) |  |  |
| skipped | [SkippedLink](#hcore-SkippedLink) | repeated | each of those links; the first 200 when there are more |






<a name="hcore-RouteTestDnsRule"></a>

### RouteTestDnsRule



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| index | [int32](#int32) |  | its index in the DNS rules |
| rule | [string](#string) |  |  |
| action | [string](#string) |  |  |






<a name="hcore-RouteTestDnsServer"></a>

### RouteTestDnsServer



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  |  |
| type | [string](#string) |  | udp, https, fakeip, hosts... |






<a name="hcore-RouteTestRequest"></a>

### RouteTestRequest
Where a connection to a domain or an address would go, without opening it.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| target | [string](#string) |  | a domain, an IP address, host:port or a URL |
| port | [uint32](#uint32) |  | the destination port when the target has none; 443 when 0 |
| network | [string](#string) |  | tcp or udp; tcp when empty |
| process | [string](#string) |  | the program the connection comes from, for the rules by app: a process name or path (chrome, chrome.exe, /usr/bin/firefox) or an Android package name (com.android.chrome); none when empty |
| address | [string](#string) |  | the IP address the program connects to: with a domain target it is used instead of asking DNS, with an empty target it is what is tested; none when empty |
| config_path | [string](#string) |  | while the core is not running, the route is tested on the config of this profile, as a start would build it, with nothing opened and no DNS asked; without it, such a test fails |
| hiddify_settings_json | [string](#string) |  | with config_path: the settings to build it with, as ChangeHiddifySettings takes them; they are not kept. The current ones when empty |






<a name="hcore-RouteTestResponse"></a>

### RouteTestResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| domain | [string](#string) |  | the domain tested; empty for an address |
| destination | [string](#string) |  | host:port the route was asked for |
| inbound | [string](#string) |  | the inbound the test came in on, as a program&#39;s connection does: the TUN when there is one, else the local proxy |
| addresses | [string](#string) | repeated | what DNS answered for the domain (a fake IP with fake DNS on) |
| dns_error | [string](#string) |  | why DNS answered nothing |
| dns_rules | [RouteTestDnsRule](#hcore-RouteTestDnsRule) | repeated | the DNS rules that matched, for the query and any resolve rule of the route |
| dns_servers | [RouteTestDnsServer](#hcore-RouteTestDnsServer) | repeated | the DNS servers asked |
| rule_index | [int32](#int32) |  | the route rule that decided, -1 when none matched (the final outbound) |
| rule | [string](#string) |  |  |
| action | [string](#string) |  | route(select), reject, hijack-dns... |
| outbound | [string](#string) |  | the outbound the route chose; empty for a reject or a DNS hijack |
| chain | [string](#string) | repeated | the outbound, then what each group in it selects now |
| error | [string](#string) |  | why such a connection would fail (rejected, no such outbound), or why the test could not run |
| offline | [bool](#bool) |  | tested on the config of config_path, with the core not running: DNS was not asked, so a domain with no address given meets no rule by IP address |
| missing_rule_sets | [string](#string) | repeated | offline: the rule sets the route rules use that could not be downloaded; they matched nothing |






<a name="hcore-SelectOutboundRequest"></a>

### SelectOutboundRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| group_tag | [string](#string) |  |  |
| outbound_tag | [string](#string) |  |  |






<a name="hcore-ServerUpgrade"></a>

### ServerUpgrade
ServerUpgrade is a compatibility path (hiddify-sing-box hiddify/sunset) that a proxy takes because
its server has not caught up with a client update. The app warns the user from warn_from, and the
path is off from remove_at: the server stops working unless it is upgraded.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | the change, which the app words: reality_classical_key_share |
| warn_from | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |
| remove_at | [google.protobuf.Timestamp](#google-protobuf-Timestamp) |  |  |






<a name="hcore-ServiceCheckAddress"></a>

### ServiceCheckAddress
The address the services see: the proxy&#39;s exit, as a geolocation service knows it. The services
that go by the address&#39;s country (Gemini, Antigravity) take it from here.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| ip | [string](#string) |  |  |
| country_code | [string](#string) |  | ISO 3166 alpha-2 upper case |
| country | [string](#string) |  |  |
| region | [string](#string) |  | the state or province |
| city | [string](#string) |  |  |
| asn | [string](#string) |  | AS13335 |
| org | [string](#string) |  |  |
| isp | [string](#string) |  |  |
| timezone | [string](#string) |  | Europe/Paris |
| latitude | [double](#double) |  |  |
| longitude | [double](#double) |  |  |
| datacenter | [bool](#bool) |  |  |
| vpn | [bool](#bool) |  |  |
| proxy | [bool](#bool) |  |  |
| tor | [bool](#bool) |  |  |
| mobile | [bool](#bool) |  |  |
| risk_score | [int32](#int32) |  | 0 to 100 |
| source | [string](#string) |  | who told: ipquery.io, or cloudflare.com, which tells only the country |






<a name="hcore-ServiceCheckReport"></a>

### ServiceCheckReport



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | the proxy the checks went through |
| results | [ServiceCheckResult](#hcore-ServiceCheckResult) | repeated | every service, in a fixed order, checking until it answers |
| done | [bool](#bool) |  |  |
| ip | [string](#string) |  | the address the services see, when found |
| address | [ServiceCheckAddress](#hcore-ServiceCheckAddress) |  | what is known of that address, when found |






<a name="hcore-ServiceCheckRequest"></a>

### ServiceCheckRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | a proxy, or a group: the proxy it uses now; none: the proxy the selection uses |






<a name="hcore-ServiceCheckResult"></a>

### ServiceCheckResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | chatgpt, claude, gemini, grok, copilot, antigravity, notebooklm, qwen, meta_ai, perplexity, netflix, youtube_premium, youtube_music, spotify, prime_video, tiktok, discord, telegram, linkedin, google_search, wikipedia_editing, steam, playstation, aws, ip_type |
| category | [ServiceCategory](#hcore-ServiceCategory) |  |  |
| status | [ServiceStatus](#hcore-ServiceStatus) |  |  |
| region | [string](#string) |  | the country the service places the proxy in, ISO 3166 alpha-2 upper case; empty when unknown |
| detail | [string](#string) |  | in technical English: why it is blocked or unknown, or what partial means |
| about | [string](#string) |  | in technical English: what the check asks and what it reads in the answers |
| steps | [ServiceCheckStep](#hcore-ServiceCheckStep) | repeated | the requests the check made, in order, once it answered |






<a name="hcore-ServiceCheckStep"></a>

### ServiceCheckStep
One request a service check made through the proxy, and what came back.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| url | [string](#string) |  |  |
| code | [int32](#int32) |  | the HTTP status; 0 when nothing came back |
| location | [string](#string) |  | where a redirect that was not followed points |
| redirects | [string](#string) | repeated | the addresses the redirects that were followed went through, in order |
| duration_ms | [int64](#int64) |  |  |
| error | [string](#string) |  | why nothing came back |
| size | [int64](#int64) |  | bytes of the body read |
| content_type | [string](#string) |  |  |
| server | [string](#string) |  | the Server header: cloudflare, a CDN, the service&#39;s own |
| found | [string](#string) | repeated | the text in the answer the verdict rests on |
| excerpt | [string](#string) |  | the start of a short text or JSON answer |
| method | [string](#string) |  | GET or POST; empty from an older core, which only showed GET |






<a name="hcore-SetSystemProxyEnabledRequest"></a>

### SetSystemProxyEnabledRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| is_enabled | [bool](#bool) |  |  |
| address | [string](#string) |  | Where the system proxy points (host:port), when enabling: the local proxy of a core that runs as root and cannot set the user&#39;s system proxy itself. |
| support_socks | [bool](#bool) |  |  |






<a name="hcore-SetupRequest"></a>

### SetupRequest
Define the message equivalent of SetupParameters


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| base_path | [string](#string) |  |  |
| working_dir | [string](#string) |  |  |
| temp_dir | [string](#string) |  |  |
| flutter_status_port | [int64](#int64) |  |  |
| listen | [string](#string) |  |  |
| secret | [string](#string) |  |  |
| debug | [bool](#bool) |  |  |
| mode | [SetupMode](#hcore-SetupMode) |  |  |
| fix_android_stack | [bool](#bool) |  |  |






<a name="hcore-SignInProxyInfo"></a>

### SignInProxyInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| port | [int32](#int32) |  | of the HTTP proxy, on 127.0.0.1 |






<a name="hcore-SignInProxyRequest"></a>

### SignInProxyRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | the proxy |
| id | [string](#string) |  | AuthChallenge.id |






<a name="hcore-SkippedLink"></a>

### SkippedLink
A link that could not be read. It holds no part of the link but its name.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| number | [int32](#int32) |  | its place among the configs of the content, from 1; comments and blank lines are not counted; 0 when it is not known (an Xray outbound, a Clash relay group) |
| reason | [string](#string) |  |  |
| name | [string](#string) |  | the name the link has, for the user and not for a log; empty when it has none |






<a name="hcore-SpeedTestRequest"></a>

### SpeedTestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | a proxy, or a group: each of its proxies; none: the proxy the selection uses |
| size | [int64](#int64) |  | bytes to move through each; 1 MB when 0, at most 50 MB |
| parallel | [int32](#int32) |  | how many proxies to measure at once; 1 when 0, at most 10. More end sooner, but share the link, so each shows less than it can |






<a name="hcore-StartRequest"></a>

### StartRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| config_path | [string](#string) |  |  |
| config_content | [string](#string) |  | Optional if configPath is not provided. |
| disable_memory_limit | [bool](#bool) |  |  |
| delay_start | [bool](#bool) |  |  |
| enable_old_command_server | [bool](#bool) |  |  |
| enable_raw_config | [bool](#bool) |  |  |
| config_name | [string](#string) |  |  |






<a name="hcore-StopRequest"></a>

### StopRequest







<a name="hcore-SystemInfo"></a>

### SystemInfo



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| memory | [int64](#int64) |  |  |
| goroutines | [int32](#int32) |  |  |
| connections_in | [int32](#int32) |  |  |
| connections_out | [int32](#int32) |  |  |
| traffic_available | [bool](#bool) |  |  |
| uplink | [int64](#int64) |  |  |
| downlink | [int64](#int64) |  |  |
| uplink_total | [int64](#int64) |  |  |
| downlink_total | [int64](#int64) |  |  |
| current_outbound | [string](#string) |  |  |
| current_profile | [string](#string) |  |  |






<a name="hcore-SystemProxyStatus"></a>

### SystemProxyStatus



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| available | [bool](#bool) |  |  |
| enabled | [bool](#bool) |  |  |






<a name="hcore-TagInProfileRequest"></a>

### TagInProfileRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | a proxy that runs, as OutboundInfo.tag |
| config_content | [string](#string) |  | the profile as saved now; the VPN core can not read the app&#39;s folder |






<a name="hcore-TagInProfileResponse"></a>

### TagInProfileResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  | the proxy&#39;s tag in that content; empty with an error |
| error | [string](#string) |  | why there is none, such as a proxy the profile no longer has |






<a name="hcore-TransferCheck"></a>

### TransferCheck
TransferCheck is a result of the automatic transfer check: a small upload, download or both through
the fastest proxies after the periodic URL tests. It is not a speed test: time_ms includes connecting.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| passed | [bool](#bool) |  |  |
| time_ms | [int32](#int32) |  | how long its transfers took when it passed; 0 otherwise |
| at | [int64](#int64) |  | when it was checked, in Unix milliseconds |






<a name="hcore-UrlTestRequest"></a>

### UrlTestRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| tag | [string](#string) |  |  |
| tags | [string](#string) | repeated | instead of tag: these proxies, a few at a time, also the ones keep top left at rest |






<a name="hcore-WarpAccount"></a>

### WarpAccount



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| account_id | [string](#string) |  |  |
| access_token | [string](#string) |  |  |






<a name="hcore-WarpGenerationResponse"></a>

### WarpGenerationResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| account | [WarpAccount](#hcore-WarpAccount) |  |  |
| log | [string](#string) |  |  |
| config | [WarpWireguardConfig](#hcore-WarpWireguardConfig) |  |  |






<a name="hcore-WarpWireguardConfig"></a>

### WarpWireguardConfig



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| private_key | [string](#string) |  |  |
| local_address_ipv4 | [string](#string) |  |  |
| local_address_ipv6 | [string](#string) |  |  |
| peer_public_key | [string](#string) |  |  |
| client_id | [string](#string) |  |  |





 


<a name="hcore-AdminBgServiceDecision"></a>

### AdminBgServiceDecision


| Name | Number | Description |
| ---- | ------ | ----------- |
| ADMIN_BG_SERVICE_NO | 0 |  |
| ADMIN_BG_SERVICE_ALREADY_CONNECTED | 1 |  |
| ADMIN_BG_SERVICE_NEEDS_ADMIN | 2 |  |
| ADMIN_BG_SERVICE_OPTIONAL_PROXY_NEED_ADMIN | 3 |  |



<a name="hcore-AdminPreference"></a>

### AdminPreference


| Name | Number | Description |
| ---- | ------ | ----------- |
| ADMIN_PREFERENCE_UNSET | 0 |  |
| ADMIN_PREFERENCE_PREFER_ADMIN | 1 |  |
| ADMIN_PREFERENCE_PREFER_NO_ADMIN | 2 |  |



<a name="hcore-CoreStates"></a>

### CoreStates
The lifecycle is owned by the core: STOPPED -&gt; STARTING -&gt; WAITING -&gt; STARTED, and STOPPING
from any running state. A start is accepted only from STOPPED. While the core runs, its
monitoring moves it between WAITING, STARTED and NO_AVAILABLE_PROXIES.

| Name | Number | Description |
| ---- | ------ | ----------- |
| STOPPED | 0 |  |
| STARTING | 1 | the background core is starting up completely |
| STARTED | 2 | the core is up and at least one proxy has a positive ping; a lost ping moves it back to WAITING |
| STOPPING | 3 | a stop was requested: reported at once, and every queued start is dropped |
| HOT_RELOADING | 4 | the running core is applying a new config (HotReload); traffic keeps flowing |
| WAITING | 5 | the core is up and no proxy has a ping yet (not tested, or the ping was lost); a positive ping moves it to STARTED |
| NO_AVAILABLE_PROXIES | 6 | the core is up and every proxy was tested and timed out; not an error, a positive ping moves it to STARTED |



<a name="hcore-EncodifyStatus"></a>

### EncodifyStatus


| Name | Number | Description |
| ---- | ------ | ----------- |
| ENCODIFY_NOT_ENCODED | 0 |  |
| ENCODIFY_DECODED | 1 |  |
| ENCODIFY_NEED_PASSWORD | 2 |  |



<a name="hcore-EnsureAdminBgServiceProgress"></a>

### EnsureAdminBgServiceProgress


| Name | Number | Description |
| ---- | ------ | ----------- |
| ENSURE_ADMIN_BG_WAITING_FOR_ELEVATION | 0 |  |
| ENSURE_ADMIN_BG_SERVICE_STARTING | 1 |  |
| ENSURE_ADMIN_BG_SERVICE_CONNECTED | 2 |  |
| ENSURE_ADMIN_BG_FAILED_PERMISSION_DENIED | 3 |  |
| ENSURE_ADMIN_BG_FAILED_OTHER | 4 |  |



<a name="hcore-FetchUrlError"></a>

### FetchUrlError
Why a download got no answer from the server, for the app to tell the user what to try.

| Name | Number | Description |
| ---- | ------ | ----------- |
| FETCH_URL_ERROR_NONE | 0 |  |
| FETCH_URL_ERROR_TIMEOUT | 1 | no answer in time: the server is down, or the network drops its packets |
| FETCH_URL_ERROR_DNS | 2 | the server&#39;s name was not found |
| FETCH_URL_ERROR_REFUSED | 3 | nothing listens at the server&#39;s address and port |
| FETCH_URL_ERROR_RESET | 4 | the connection was cut while it was set up, often by a filter |
| FETCH_URL_ERROR_UNREACHABLE | 5 | the device has no route to the server: it is offline |
| FETCH_URL_ERROR_TLS | 6 | the TLS handshake failed |
| FETCH_URL_ERROR_CERTIFICATE | 7 | the server&#39;s certificate is not valid for it |
| FETCH_URL_ERROR_OTHER | 8 |  |
| FETCH_URL_ERROR_TOO_LARGE | 9 | the body is over the 16 MiB limit |



<a name="hcore-LogLevel"></a>

### LogLevel


| Name | Number | Description |
| ---- | ------ | ----------- |
| TRACE | 0 |  |
| DEBUG | 1 |  |
| INFO | 2 |  |
| WARNING | 3 |  |
| ERROR | 4 |  |
| FATAL | 5 |  |



<a name="hcore-LogType"></a>

### LogType


| Name | Number | Description |
| ---- | ------ | ----------- |
| CORE | 0 |  |
| SERVICE | 1 |  |
| CONFIG | 2 |  |
| SINGBOX | 3 | a line of sing-box itself (connections, DNS, routing), with its own level |



<a name="hcore-MessageType"></a>

### MessageType


| Name | Number | Description |
| ---- | ------ | ----------- |
| EMPTY | 0 |  |
| EMPTY_CONFIGURATION | 1 |  |
| START_COMMAND_SERVER | 2 |  |
| CREATE_SERVICE | 3 |  |
| START_SERVICE | 4 |  |
| UNEXPECTED_ERROR | 5 |  |
| ALREADY_STARTED | 6 |  |
| ALREADY_STOPPED | 7 |  |
| INSTANCE_NOT_FOUND | 8 |  |
| INSTANCE_NOT_STOPPED | 9 |  |
| INSTANCE_NOT_STARTED | 10 |  |
| ERROR_BUILDING_CONFIG | 11 |  |
| ERROR_PARSING_CONFIG | 12 |  |
| ERROR_READING_CONFIG | 13 |  |
| ERROR_EXTENSION | 14 |  |
| HOT_RELOAD_FAILED | 15 | HotReload could not apply the config (e.g. the TUN inbound changed); the running core is unchanged, restart it to apply the config |
| EGRESS_FORWARDING_ON | 16 | With NO_AVAILABLE_PROXIES, on Windows in VPN mode: IPv4 forwarding is on for the network adapter the core&#39;s connections leave by (its name is the message), so Windows sends them back into the VPN. DisableEgressForwarding turns it off. |



<a name="hcore-NetworkCheckId"></a>

### NetworkCheckId
One check of NetworkCheck.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NETWORK_CHECK_HTTP | 0 | a plain HTTP request that the server answers with 204; another answer is a login page or a filter |
| NETWORK_CHECK_SYSTEM_DNS | 1 | a name looked up with the device&#39;s own DNS servers, the way DNS tunnels reach their server |
| NETWORK_CHECK_UDP_DNS | 2 | a name looked up over UDP port 53 at public resolvers; an answer in 10.10.34.0/24 was injected |
| NETWORK_CHECK_TLS | 3 | a TLS handshake, with the ClientHello of Chrome, to a few well known sites |
| NETWORK_CHECK_QUIC | 4 | a QUIC handshake (UDP) to a few well known sites |
| NETWORK_CHECK_IPV6 | 5 | a TCP connection to public IPv6 addresses |



<a name="hcore-NetworkCheckStatus"></a>

### NetworkCheckStatus


| Name | Number | Description |
| ---- | ------ | ----------- |
| NETWORK_CHECK_STATUS_CHECKING | 0 |  |
| NETWORK_CHECK_STATUS_OK | 1 | every target answered as it should |
| NETWORK_CHECK_STATUS_PARTIAL | 2 | some targets answered as they should, or some answered in a wrong way (a login page, an injected DNS answer, a certificate that is not the site&#39;s) |
| NETWORK_CHECK_STATUS_FAILED | 3 | no target answered |



<a name="hcore-NetworkSuggestion"></a>

### NetworkSuggestion
What NetworkCheck found can get out, from the checks that passed.

| Name | Number | Description |
| ---- | ------ | ----------- |
| NETWORK_SUGGESTION_UNKNOWN | 0 | the checks are still running |
| NETWORK_SUGGESTION_OPEN | 1 | TLS reaches every site: the network does not look filtered, any protocol should work |
| NETWORK_SUGGESTION_TLS | 2 | TLS reaches some sites: proxies over TLS (REALITY, a CDN, a fragmented ClientHello) should work |
| NETWORK_SUGGESTION_UDP | 3 | no TLS, but QUIC passes: protocols over UDP (Hysteria2, TUIC, WireGuard, WARP) may work |
| NETWORK_SUGGESTION_DNS_TUNNEL | 4 | only DNS gets out: a DNS tunnel (DNSTT, MasterDNS, Soar) is what is left |
| NETWORK_SUGGESTION_CAPTIVE | 5 | plain HTTP gets a page of the network instead: sign in to the network (a hotel&#39;s Wi-Fi) first |
| NETWORK_SUGGESTION_OFFLINE | 6 | nothing got through: the device is offline, or the network blocks everything |
| NETWORK_SUGGESTION_PLAIN | 7 | plain HTTP passes but TLS and QUIC do not: proxies without TLS (VMess or VLESS over WebSocket or HTTP on port 80, maybe behind a CDN) may work |



<a name="hcore-Protection"></a>

### Protection
How a profile&#39;s content is protected (config encryption with the app key).

| Name | Number | Description |
| ---- | ------ | ----------- |
| PROTECTION_NONE | 0 |  |
| PROTECTION_FIELDS | 1 | sensitive values are &#34;enc:...&#34; strings; the rest is readable and editable |
| PROTECTION_FULL | 2 | the whole content is encrypted: no edit, no share, not written in plain anywhere |



<a name="hcore-ServiceCategory"></a>

### ServiceCategory


| Name | Number | Description |
| ---- | ------ | ----------- |
| SERVICE_CATEGORY_AI | 0 |  |
| SERVICE_CATEGORY_STREAMING | 1 |  |
| SERVICE_CATEGORY_SOCIAL | 2 |  |
| SERVICE_CATEGORY_IP_REPUTATION | 3 | whether sites take the proxy&#39;s address for a bot or a proxy |



<a name="hcore-ServiceStatus"></a>

### ServiceStatus


| Name | Number | Description |
| ---- | ------ | ----------- |
| SERVICE_STATUS_CHECKING | 0 |  |
| SERVICE_STATUS_AVAILABLE | 1 |  |
| SERVICE_STATUS_PARTIAL | 2 | works in part: Netflix originals only, a datacenter address |
| SERVICE_STATUS_BLOCKED | 3 | the service refuses the proxy&#39;s region or address |
| SERVICE_STATUS_UNKNOWN | 4 | it answered in a way the check does not know |
| SERVICE_STATUS_FAILED | 5 | no answer through the proxy |



<a name="hcore-SetupMode"></a>

### SetupMode


| Name | Number | Description |
| ---- | ------ | ----------- |
| OLD | 0 |  |
| GRPC_NORMAL | 1 |  |
| GRPC_BACKGROUND | 2 |  |
| GRPC_NORMAL_INSECURE | 3 |  |
| GRPC_BACKGROUND_INSECURE | 4 |  |



<a name="hcore-Status"></a>

### Status
Connection state of an outbound or endpoint (mirrors adapter.Status).

| Name | Number | Description |
| ---- | ------ | ----------- |
| READY | 0 |  |
| CONNECTING | 1 |  |
| RECONNECTING | 2 |  |
| SEARCHING | 3 |  |
| FAILED | 4 |  |
| REGISTERING | 5 |  |


 

 

 



<a name="v2_hcore_hcore_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hcore/hcore_service.proto


 

 

 


<a name="hcore-Core"></a>

### Core


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| Start | [StartRequest](#hcore-StartRequest) | [CoreInfoResponse](#hcore-CoreInfoResponse) |  |
| CoreInfoListener | [.hcommon.Empty](#hcommon-Empty) | [CoreInfoResponse](#hcore-CoreInfoResponse) stream |  |
| OutboundsInfo | [.hcommon.Empty](#hcommon-Empty) | [OutboundGroupList](#hcore-OutboundGroupList) stream |  |
| MainOutboundsInfo | [.hcommon.Empty](#hcommon-Empty) | [OutboundGroupList](#hcore-OutboundGroupList) stream |  |
| GetSystemInfo | [.hcommon.Empty](#hcommon-Empty) | [SystemInfo](#hcore-SystemInfo) |  |
| GetSystemInfoStream | [.hcommon.Empty](#hcommon-Empty) | [SystemInfo](#hcore-SystemInfo) stream |  |
| Setup | [SetupRequest](#hcore-SetupRequest) | [.hcommon.Response](#hcommon-Response) |  |
| Parse | [ParseRequest](#hcore-ParseRequest) | [ParseResponse](#hcore-ParseResponse) |  |
| ChangeHiddifySettings | [ChangeHiddifySettingsRequest](#hcore-ChangeHiddifySettingsRequest) | [CoreInfoResponse](#hcore-CoreInfoResponse) |  |
| StartService | [StartRequest](#hcore-StartRequest) | [CoreInfoResponse](#hcore-CoreInfoResponse) | rpc GenerateConfig (GenerateConfigRequest) returns (GenerateConfigResponse); |
| Stop | [.hcommon.Empty](#hcommon-Empty) | [CoreInfoResponse](#hcore-CoreInfoResponse) |  |
| Restart | [StartRequest](#hcore-StartRequest) | [CoreInfoResponse](#hcore-CoreInfoResponse) |  |
| HotReload | [StartRequest](#hcore-StartRequest) | [CoreInfoResponse](#hcore-CoreInfoResponse) | Apply the config to the running core without restarting it: outbounds, endpoints, inbounds (not TUN), DNS servers/rules/final and route rules/rule sets/final may change. Anything else, or a changed TUN inbound, returns HOT_RELOAD_FAILED and leaves the core running unchanged. When the core is stopped, it is started like Start. |
| SelectOutbound | [SelectOutboundRequest](#hcore-SelectOutboundRequest) | [.hcommon.Response](#hcommon-Response) |  |
| UrlTest | [UrlTestRequest](#hcore-UrlTestRequest) | [.hcommon.Response](#hcommon-Response) |  |
| UrlTestActive | [.hcommon.Empty](#hcommon-Empty) | [.hcommon.Response](#hcommon-Response) |  |
| UploadTest | [SpeedTestRequest](#hcore-SpeedTestRequest) | [.hcommon.Response](#hcommon-Response) | Measure the upload or download speed through a proxy, or each proxy of a group, at speed.cloudflare.com; the results come with the outbounds info (upload_speed, download_speed). |
| DownloadTest | [SpeedTestRequest](#hcore-SpeedTestRequest) | [.hcommon.Response](#hcommon-Response) |  |
| ClearSpeedTests | [.hcommon.Empty](#hcommon-Empty) | [.hcommon.Response](#hcommon-Response) | Forgets every speed test result, of this run and the earlier ones kept. |
| GenerateWarpConfig | [GenerateWarpConfigRequest](#hcore-GenerateWarpConfigRequest) | [WarpGenerationResponse](#hcore-WarpGenerationResponse) |  |
| GetSystemProxyStatus | [.hcommon.Empty](#hcommon-Empty) | [SystemProxyStatus](#hcore-SystemProxyStatus) |  |
| SetSystemProxyEnabled | [SetSystemProxyEnabledRequest](#hcore-SetSystemProxyEnabledRequest) | [.hcommon.Response](#hcommon-Response) |  |
| LogListener | [LogRequest](#hcore-LogRequest) | [LogMessage](#hcore-LogMessage) stream |  |
| Close | [CloseRequest](#hcore-CloseRequest) | [.hcommon.Empty](#hcommon-Empty) |  |
| GetLANIP | [.hcommon.Empty](#hcommon-Empty) | [LANIPResponse](#hcore-LANIPResponse) |  |
| IsAdmin | [.hcommon.Empty](#hcommon-Empty) | [IsAdminResponse](#hcore-IsAdminResponse) | Whether this core process already has administrator/root rights (same token as the app). |
| NeedAdminBgService | [NeedAdminBgServiceRequest](#hcore-NeedAdminBgServiceRequest) | [NeedAdminBgServiceResponse](#hcore-NeedAdminBgServiceResponse) | Windows/Linux: whether elevated admin_bgservice is required for this connect. |
| EnsureAdminBgService | [EnsureAdminBgServiceRequest](#hcore-EnsureAdminBgServiceRequest) | [EnsureAdminBgServiceEvent](#hcore-EnsureAdminBgServiceEvent) stream | Windows/Linux: install/start admin_bgservice if needed and start the bg core until STARTED. |
| ListCrashReports | [.hcommon.Empty](#hcommon-Empty) | [CrashReportList](#hcore-CrashReportList) | The crash reports in this core&#39;s working directory: the archived ones (crash_reports, oom_reports) and the live stderr files that hold a crash, newest last. |
| ExportDiagnostics | [ExportDiagnosticsRequest](#hcore-ExportDiagnosticsRequest) | [ExportDiagnosticsResponse](#hcore-ExportDiagnosticsResponse) | A zip of this core&#39;s diagnostics: the crash, OOM and power reports, the stderr and core log files, the previous run&#39;s goroutines (a snapshot the core writes every minute while connected, kept aside at the next start), the running config with servers and secrets removed, and the files the request adds. Text is scrubbed of addresses, links and secrets. Returns the zip&#39;s path, and its bytes when the request asks for them (a core in another process, whose files the app cannot read). |
| FetchUrl | [FetchUrlRequest](#hcore-FetchUrlRequest) | [FetchUrlResponse](#hcore-FetchUrlResponse) | Downloads a URL directly (not through the core&#39;s outbounds), with the TLS handshake of Chrome, so a server or a middlebox that drops other TLS clients still answers. Every download of the app goes through it. While connected, the app gives the connection&#39;s local port (proxy), or tells that a VPN runs (vpn); that way is tried first, so the download goes the way the user&#39;s other apps go and its name is looked up by the connection. When the direct download gets no answer: for a URL on GitHub (often blocked), the same file on jsDelivr (cdn.jsdelivr.net/gh/&lt;user&gt;/&lt;repo&gt;@&lt;ref&gt;/&lt;path&gt;) with the TLS ClientHello fragmented, then github_proxy when it is set; for any other https URL, the same URL with the ClientHello fragmented. A failed download is a response with its error set, not a gRPC error. |
| DownloadFile | [DownloadFileRequest](#hcore-DownloadFileRequest) | [DownloadFileProgress](#hcore-DownloadFileProgress) stream | Downloads a URL to a file, the ways FetchUrl tries, with no size limit, for large files such as an update of the app. Each way gives up after 30 s without data. Cancelling the call stops it. |
| StartDeepSearch | [DeepSearchRequest](#hcore-DeepSearchRequest) | [.hcommon.Response](#hcommon-Response) | Starts a deep search on a proxy whose search for a way through gave up after its time (OutboundInfo.deep_search_available: WARP&#39;s endpoint scanner, Psiphon as the unblocker): no time limit and more workers, for hours maybe, at the cost of battery and CPU. The app asks the user first. |
| CheckServices | [ServiceCheckRequest](#hcore-ServiceCheckRequest) | [ServiceCheckReport](#hcore-ServiceCheckReport) stream | Checks, through one proxy, whether services such as ChatGPT, Netflix or Google Search work and in which region they place it. Runs only when asked, for one proxy at a time (a group: the proxy it uses now). The report comes again as each service answers, the last one with done. |
| EncodifyEncode | [EncodifyEncodeRequest](#hcore-EncodifyEncodeRequest) | [EncodifyEncodeResponse](#hcore-EncodifyEncodeResponse) | encodify: write any text as Persian or English looking text, and back (method detected). |
| EncodifyDecode | [EncodifyDecodeRequest](#hcore-EncodifyDecodeRequest) | [EncodifyDecodeResponse](#hcore-EncodifyDecodeResponse) |  |
| ConfigEncrypt | [ConfigEncryptRequest](#hcore-ConfigEncryptRequest) | [ConfigEncryptResponse](#hcore-ConfigEncryptResponse) | Config encryption with the app key: encrypt, and inspect (protection, password, public key) without revealing the content. |
| ConfigInspect | [ConfigInspectRequest](#hcore-ConfigInspectRequest) | [ConfigInspectResponse](#hcore-ConfigInspectResponse) |  |
| ExportLinks | [ExportLinksRequest](#hcore-ExportLinksRequest) | [ExportLinksResponse](#hcore-ExportLinksResponse) | Writes the proxies of a config (sing-box JSON, or any content that Parse reads) as share links. An encrypted one is refused. What a link has no place for is told with it. |
| ClearUsedMarks | [.hcommon.Empty](#hcommon-Empty) | [.hcommon.Response](#hcommon-Response) | Forgets which proxies the user picked before (OutboundInfo.last_use), of this run and the earlier ones. |
| NetworkCheck | [.hcommon.Empty](#hcommon-Empty) | [NetworkCheckReport](#hcore-NetworkCheckReport) stream | Checks what the network lets through, from the device and without any proxy: plain HTTP (a login page answers instead), the system&#39;s DNS, DNS to public resolvers over UDP, TLS, QUIC and IPv6, then suggests the kind of protocol that can get out. Runs only when asked: a few seconds, about a dozen connections. Meant for when the VPN is off: while it is on, the probes may go through it. The report comes again as each check answers, the last one with done. |
| FilternetReport | [FilternetReportRequest](#hcore-FilternetReportRequest) | [FilternetReportEvent](#hcore-FilternetReportEvent) stream | Runs FilterNet (github.com/v7lthronyx1/filternet, by Aiden Azad) and returns its report: DNS, QUIC and DoQ, TLS (SNI) and HTTP filtering, Fastly and cloud provider blocks, and a speed test of domestic against international servers, with a verdict that tells a bad modem or antenna from the operator&#39;s filtering. The device&#39;s IP is hidden in the report. Up to a few minutes, a few dozen connections plus the speed test downloads; runs only when asked. Like NetworkCheck it uses no proxy and is meant for when the VPN is off. The progress comes as it runs, the last one with done and the HTML report. |
| ConnectionsListener | [ConnectionsRequest](#hcore-ConnectionsRequest) | [ConnectionList](#hcore-ConnectionList) stream | The connections the core carries, with the rule and outbounds each took and its traffic, sent again every interval while the core runs. Needs the Clash API (enable-clash-api), which keeps the list; the program of each connection needs find-process. |
| CloseConnection | [CloseConnectionRequest](#hcore-CloseConnectionRequest) | [.hcommon.Response](#hcommon-Response) | Closes one connection, or all of them. |
| TestRoute | [RouteTestRequest](#hcore-RouteTestRequest) | [RouteTestResponse](#hcore-RouteTestResponse) | Tells where a connection to a domain or an address would go, without opening it: what DNS answers and through which DNS rules and servers, then the route rule, the outbound and what each group selects now. The sniffer is assumed to find the domain. A failed test is a response with its error set, not a gRPC error. |
| AppControlListener | [.hcommon.Empty](#hcommon-Empty) | [AppControlRequest](#hcore-AppControlRequest) stream | Control of the running app from the command line (HiddifyCli app ...). The app listens with AppControlListener and answers each request with AppControlReply; the command line calls AppControl, which the core hands to the app and answers with the app&#39;s reply. The core only relays: the app decides, as when its own buttons are used. |
| AppControlReply | [AppControlResponse](#hcore-AppControlResponse) | [.hcommon.Empty](#hcommon-Empty) |  |
| AppControl | [AppControlRequest](#hcore-AppControlRequest) | [AppControlResponse](#hcore-AppControlResponse) |  |
| GetCoreVersion | [.hcommon.Empty](#hcommon-Empty) | [CoreVersionResponse](#hcore-CoreVersionResponse) | The version and the commit this core was built from, for the app&#39;s About page and reports. |
| DisableEgressForwarding | [.hcommon.Empty](#hcommon-Empty) | [.hcommon.Response](#hcommon-Response) | Turns IPv4 forwarding off on the adapter EGRESS_FORWARDING_ON named, until the core stops, then tests the proxies again. It ends a mobile hotspot or a shared connection on that adapter, so the app calls it only when the user asks. Needs the administrator rights a VPN core has. A failure is a response with code FAILED, not a gRPC error. |
| AnswerAuthChallenge | [AnswerAuthChallengeRequest](#hcore-AnswerAuthChallengeRequest) | [.hcommon.Response](#hcommon-Response) | Answers the form the VPN server of a proxy waits with (OutboundInfo.auth_challenge). The outcome comes with the outbounds info: the proxy connects, or shows the next form. A failure, such as a form the server no longer waits for, is a response with code FAILED, not a gRPC error. |
| SignInProxy | [SignInProxyRequest](#hcore-SignInProxyRequest) | [SignInProxyInfo](#hcore-SignInProxyInfo) stream | Opens an HTTP proxy on 127.0.0.1 for the page of AuthChallenge.browser, for as long as the call is open. The page takes the way of the VPN&#39;s own login: without it, it would go into the VPN that waits for it. |
| TagInProfile | [TagInProfileRequest](#hcore-TagInProfileRequest) | [TagInProfileResponse](#hcore-TagInProfileResponse) | Tells the tag a running proxy has in its profile as saved, to share or edit it: a proxy keeps the tag it runs with when an update of the profile renames or renumbers it. For a proxy a chain hop took from another profile, that profile&#39;s content is given. A proxy not found is a response with its error set, not a gRPC error. |
| PanelUsers | [.hcommon.Empty](#hcommon-Empty) | [PanelUserList](#hcore-PanelUserList) | The small panel&#39;s users, kept by this core. The app sends them back in the settings (HiddifyOptions.panel.users), which the engine serves. A refused change (a name or password taken) is a gRPC error with code InvalidArgument. |
| PanelSaveUser | [PanelUser](#hcore-PanelUser) | [PanelUserList](#hcore-PanelUserList) |  |
| PanelDeleteUser | [PanelUserID](#hcore-PanelUserID) | [PanelUserList](#hcore-PanelUserList) |  |
| PanelStatus | [.hcommon.Empty](#hcommon-Empty) | [PanelStatusResponse](#hcore-PanelStatusResponse) | The traffic the engine counted for the users, and what their clients need. Ask the core that runs the connection. |
| PanelMergeTraffic | [PanelStoreTraffic](#hcore-PanelStoreTraffic) | [PanelStoreTraffic](#hcore-PanelStoreTraffic) | Gives the app&#39;s own core what the engine counted (PanelStatus), which may be another program, such as the VPN service of a desktop. It adds what is new to its own count and answers with the whole one, whichever core counted it. |
| PanelResetTraffic | [PanelUserID](#hcore-PanelUserID) | [.hcommon.Response](#hcommon-Response) | Ask the app&#39;s own core, after PanelMergeTraffic. |

 



<a name="v2_hcore_adminbgservice_admin_bg-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hcore/adminbgservice/admin_bg.proto



<a name="adminbgservice-AdminBgResponse"></a>

### AdminBgResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| message | [string](#string) |  |  |
| system_proxy | [string](#string) |  | Where the running engine&#39;s system proxy points (host:port), empty when it has none. The service runs as root and cannot set the user&#39;s system proxy: the app&#39;s own core sets it. |
| system_proxy_socks | [bool](#bool) |  |  |
| kill_switch_firewall | [bool](#bool) |  | Whether the kill switch&#39;s firewall rule (WFP, nftables, pf) is in place: nothing leaves the computer outside the tunnel. It stays when the engine or the service dies, and goes when the user stops, the kill switch is turned off, or ReleaseKillSwitch is called. |
| kill_switch_detail | [string](#string) |  | A line on the rule for the user: what it lets through, or why it is not in place. |






<a name="adminbgservice-AdminBgStartRequest"></a>

### AdminBgStartRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| ipv6 | [bool](#bool) |  |  |
| server_port | [int32](#int32) |  |  |
| server_username | [string](#string) |  |  |
| server_password | [string](#string) |  |  |
| strict_route | [bool](#bool) |  |  |
| endpoint_independent_nat | [bool](#bool) |  |  |
| stack | [string](#string) |  |  |
| config_content | [string](#string) |  | Full-core start (macOS root daemon): config snapshot, settings, and local resources. |
| config_name | [string](#string) |  |  |
| settings_json | [string](#string) |  |  |
| resources | [AdminBgStartRequest.ResourcesEntry](#adminbgservice-AdminBgStartRequest-ResourcesEntry) | repeated |  |
| disable_memory_limit | [bool](#bool) |  |  |
| owner_pid | [int32](#int32) |  | When set, the daemon stops once this process is gone (app quit or crash). |
| proxy_only | [bool](#bool) |  | Runs the engine without its TUN (a proxy mode that needs administrator rights). |






<a name="adminbgservice-AdminBgStartRequest-ResourcesEntry"></a>

### AdminBgStartRequest.ResourcesEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [bytes](#bytes) |  |  |






<a name="adminbgservice-AdminBgStopRequest"></a>

### AdminBgStopRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| keep_kill_switch | [bool](#bool) |  | The app stops the engine by itself (a start that failed, a service that hung), not the user: the kill switch&#39;s firewall stays. Unset is the user&#39;s stop, which removes it. |





 

 

 

 



<a name="v2_hcore_adminbgservice_admin_bg_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hcore/adminbgservice/admin_bg_service.proto


 

 

 


<a name="adminbgservice-HiddifyAdminBG"></a>

### HiddifyAdminBG
Elevated background core control API (Windows/Linux OS service, macOS root daemon).

| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| Start | [AdminBgStartRequest](#adminbgservice-AdminBgStartRequest) | [AdminBgResponse](#adminbgservice-AdminBgResponse) |  |
| Reload | [AdminBgStartRequest](#adminbgservice-AdminBgStartRequest) | [AdminBgResponse](#adminbgservice-AdminBgResponse) | Applies a changed configuration to the running engine without restarting it. |
| Restart | [AdminBgStartRequest](#adminbgservice-AdminBgStartRequest) | [AdminBgResponse](#adminbgservice-AdminBgResponse) | Stops the running engine and starts it with the request: a change a reload cannot apply. |
| Stop | [AdminBgStopRequest](#adminbgservice-AdminBgStopRequest) | [AdminBgResponse](#adminbgservice-AdminBgResponse) |  |
| Status | [.hcommon.Empty](#hcommon-Empty) | [AdminBgResponse](#adminbgservice-AdminBgResponse) |  |
| Exit | [.hcommon.Empty](#hcommon-Empty) | [AdminBgResponse](#adminbgservice-AdminBgResponse) |  |
| ReleaseKillSwitch | [.hcommon.Empty](#hcommon-Empty) | [AdminBgResponse](#adminbgservice-AdminBgResponse) | Removes the kill switch&#39;s firewall rule now, whether or not an engine runs: the user turned the kill switch or its firewall off while disconnected. |

 



<a name="v2_hello_hello-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hello/hello.proto



<a name="hello-HelloRequest"></a>

### HelloRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| name | [string](#string) |  |  |






<a name="hello-HelloResponse"></a>

### HelloResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| message | [string](#string) |  |  |





 

 

 

 



<a name="v2_hello_hello_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hello/hello_service.proto


 

 

 


<a name="hello-Hello"></a>

### Hello


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| SayHello | [HelloRequest](#hello-HelloRequest) | [HelloResponse](#hello-HelloResponse) |  |
| SayHelloStream | [HelloRequest](#hello-HelloRequest) stream | [HelloResponse](#hello-HelloResponse) stream |  |

 



<a name="v2_hiddifyoptions_hiddify_options-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## v2/hiddifyoptions/hiddify_options.proto



<a name="hiddifyoptions-DNSOptions"></a>

### DNSOptions
DNSOptions defines DNS-related configuration options.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| remote_dns_address | [string](#string) |  | Remote DNS server address. |
| remote_dns_domain_strategy | [DomainStrategy](#hiddifyoptions-DomainStrategy) |  | Strategy for resolving domains with remote DNS. |
| direct_dns_address | [string](#string) |  | Direct DNS server address. |
| direct_dns_domain_strategy | [DomainStrategy](#hiddifyoptions-DomainStrategy) |  | Strategy for resolving domains with direct DNS. |
| independent_dns_cache | [bool](#bool) |  | If true, enables independent DNS caching. |
| enable_fake_dns | [bool](#bool) |  | If true, enables fake DNS responses. |
| enable_dns_routing | [bool](#bool) |  | If true, enables DNS routing. |






<a name="hiddifyoptions-HiddifyOptions"></a>

### HiddifyOptions
HiddifyOptions defines the configuration options for the Hiddify application.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enable_full_config | [bool](#bool) |  | Enables full configuration options. |
| log_level | [string](#string) |  | Specifies the logging level (e.g., INFO, DEBUG). |
| log_file | [string](#string) |  | Path to the log file. |
| enable_clash_api | [bool](#bool) |  | Indicates whether the Clash API is enabled. |
| clash_api_port | [uint32](#uint32) |  | Port for the Clash API (using uint32 for compatibility). |
| web_secret | [string](#string) |  | Secret key for accessing the Clash API. |
| region | [string](#string) |  | Region for the application. |
| block_ads | [bool](#bool) |  | If true, blocks ads. |
| use_xray_core_when_possible | [bool](#bool) |  | If true, use XRay core when possible. |
| rules | [Rule](#hiddifyoptions-Rule) | repeated | List of routing rules for traffic management. |
| warp | [WarpOptions](#hiddifyoptions-WarpOptions) |  | Configuration options for Warp. |
| warp2 | [WarpOptions](#hiddifyoptions-WarpOptions) |  | Additional configuration options for a second Warp instance. |
| mux | [MuxOptions](#hiddifyoptions-MuxOptions) |  | Configuration options for multiplexing. |
| tls_tricks | [TLSTricks](#hiddifyoptions-TLSTricks) |  | Options for TLS tricks. |
| dns_options | [DNSOptions](#hiddifyoptions-DNSOptions) |  | DNS-related options. |
| inbound_options | [InboundOptions](#hiddifyoptions-InboundOptions) |  | Inbound connection options. |
| url_test_options | [URLTestOptions](#hiddifyoptions-URLTestOptions) |  | URL test configuration options. |
| route_options | [RouteOptions](#hiddifyoptions-RouteOptions) |  | Routing-related options. |






<a name="hiddifyoptions-InboundOptions"></a>

### InboundOptions
InboundOptions defines the configuration options for inbound connections.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enable_tun | [bool](#bool) |  | If true, enables TUN interface. |
| enable_tun_service | [bool](#bool) |  | If true, enables TUN service. |
| set_system_proxy | [bool](#bool) |  | If true, sets the system proxy. |
| mixed_port | [uint32](#uint32) |  | Port for mixed traffic (using uint32 for compatibility). |
| tproxy_port | [uint32](#uint32) |  | Port for TProxy connections (using uint32 for compatibility). |
| redirect_port | [uint32](#uint32) |  | Port for TProxy connections (using uint32 for compatibility). |
| direct_port | [uint32](#uint32) |  | Port for local DNS service (using uint32 for compatibility). |
| mtu | [uint32](#uint32) |  | Maximum Transmission Unit size (using uint32 for compatibility). |
| strict_route | [bool](#bool) |  | If true, enforces strict routing. |
| tun_stack | [string](#string) |  | Specifies the TUN stack to use. |






<a name="hiddifyoptions-IntRange"></a>

### IntRange
IntRange defines a range of integers for various configurations.
It includes the starting and ending values of the range.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| from | [int32](#int32) |  | Starting value of the range. |
| to | [int32](#int32) |  | Ending value of the range. |






<a name="hiddifyoptions-MuxOptions"></a>

### MuxOptions
MuxOptions defines options for multiplexing connections.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enable | [bool](#bool) |  | If true, enables multiplexing. |
| padding | [bool](#bool) |  | If true, enables padding for multiplexed connections. |
| max_streams | [int32](#int32) |  | Maximum number of streams allowed (using int32). |
| protocol | [string](#string) |  | Protocol used for multiplexing. |






<a name="hiddifyoptions-RouteOptions"></a>

### RouteOptions
RouteOptions defines options related to traffic routing.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| resolve_destination | [bool](#bool) |  | If true, resolves the destination address. |
| ipv6_mode | [DomainStrategy](#hiddifyoptions-DomainStrategy) |  | Strategy for handling IPv6 addresses. |
| bypass_lan | [bool](#bool) |  | If true, bypasses LAN connections. |
| allow_connection_from_lan | [bool](#bool) |  | If true, allows connections from LAN. |






<a name="hiddifyoptions-Rule"></a>

### Rule
Rule defines routing rules for managing traffic.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| rule_set_url | [string](#string) |  | URL of the rule set. |
| domains | [string](#string) |  | List of domains affected by this rule. |
| ip | [string](#string) |  | IP address associated with this rule. |
| port | [string](#string) |  | Port number associated with this rule. |
| network | [string](#string) |  | Network type (e.g., IPv4, IPv6). |
| protocol | [string](#string) |  | Protocol type (e.g., TCP, UDP). |
| outbound | [string](#string) |  | Outbound traffic handling (e.g., allow, deny). |






<a name="hiddifyoptions-TLSTricks"></a>

### TLSTricks
TLSTricks defines options for TLS tricks to obfuscate traffic.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| enable_fragment | [bool](#bool) |  | If true, enables fragmentation of packets. |
| fragment_size | [IntRange](#hiddifyoptions-IntRange) |  | Size of fragments to be used. |
| fragment_sleep | [IntRange](#hiddifyoptions-IntRange) |  | Sleep time between fragments. |
| mixed_sni_case | [bool](#bool) |  | If true, enables mixed SNI case for obfuscation. |
| enable_padding | [bool](#bool) |  | If true, enables padding of packets. |
| padding_size | [IntRange](#hiddifyoptions-IntRange) |  | Size of padding to be used. |






<a name="hiddifyoptions-URLTestOptions"></a>

### URLTestOptions
URLTestOptions defines the configuration options for URL testing.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| connection_test_url | [string](#string) |  | URL used for connection testing. |
| url_test_interval | [int64](#int64) |  | Interval for URL tests in milliseconds. |






<a name="hiddifyoptions-WarpAccount"></a>

### WarpAccount
WarpAccount defines account details for Warp.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| account_id | [string](#string) |  | Unique account identifier. |
| access_token | [string](#string) |  | Access token for the account. |






<a name="hiddifyoptions-WarpOptions"></a>

### WarpOptions
WarpOptions defines configuration options for Warp.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  | Unique identifier for the Warp configuration. |
| enable_warp | [bool](#bool) |  | If true, enables Warp functionality. |
| mode | [string](#string) |  | Operating mode for Warp. |
| wireguard_config | [WarpWireguardConfig](#hiddifyoptions-WarpWireguardConfig) |  | Configuration for WireGuard (defined elsewhere). |
| fake_packets | [string](#string) |  | Fake packet configuration. |
| fake_packet_size | [IntRange](#hiddifyoptions-IntRange) |  | Size of fake packets. |
| fake_packet_delay | [IntRange](#hiddifyoptions-IntRange) |  | Delay for sending fake packets. |
| fake_packet_mode | [string](#string) |  | Mode for sending fake packets. |
| clean_ip | [string](#string) |  | Clean IP address to use. |
| clean_port | [uint32](#uint32) |  | Port for clean traffic (using uint32 for compatibility). |
| account | [WarpAccount](#hiddifyoptions-WarpAccount) |  | Account details for Warp (defined elsewhere). |






<a name="hiddifyoptions-WarpWireguardConfig"></a>

### WarpWireguardConfig
WarpWireguardConfig defines the configuration details for WireGuard.


| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| private_key | [string](#string) |  | Private key for WireGuard. |
| local_address_ipv4 | [string](#string) |  | Local IPv4 address for WireGuard. |
| local_address_ipv6 | [string](#string) |  | Local IPv6 address for WireGuard. |
| peer_public_key | [string](#string) |  | Peer public key for WireGuard. |
| client_id | [string](#string) |  | Client identifier for WireGuard. |





 


<a name="hiddifyoptions-DomainStrategy"></a>

### DomainStrategy
DomainStrategy defines the strategies for IP address preference when resolving domain names.

| Name | Number | Description |
| ---- | ------ | ----------- |
| as_is | 0 | As it is. |
| prefer_ipv4 | 1 | Prefer IPv4 addresses. |
| prefer_ipv6 | 2 | Prefer IPv6 addresses. |
| ipv4_only | 3 | Only use IPv4 addresses. |
| ipv6_only | 4 | Only use IPv6 addresses. |


 

 

 



<a name="extension_extension-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## extension/extension.proto



<a name="extension-EditExtensionRequest"></a>

### EditExtensionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| extension_id | [string](#string) |  |  |
| enable | [bool](#bool) |  |  |






<a name="extension-ExtensionActionResult"></a>

### ExtensionActionResult



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| extension_id | [string](#string) |  |  |
| code | [hcommon.ResponseCode](#hcommon-ResponseCode) |  |  |
| message | [string](#string) |  |  |






<a name="extension-ExtensionList"></a>

### ExtensionList



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| extensions | [ExtensionMsg](#extension-ExtensionMsg) | repeated |  |






<a name="extension-ExtensionMsg"></a>

### ExtensionMsg



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| id | [string](#string) |  |  |
| title | [string](#string) |  |  |
| description | [string](#string) |  |  |
| enable | [bool](#bool) |  |  |






<a name="extension-ExtensionRequest"></a>

### ExtensionRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| extension_id | [string](#string) |  |  |
| data | [ExtensionRequest.DataEntry](#extension-ExtensionRequest-DataEntry) | repeated |  |






<a name="extension-ExtensionRequest-DataEntry"></a>

### ExtensionRequest.DataEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |






<a name="extension-ExtensionResponse"></a>

### ExtensionResponse



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| type | [ExtensionResponseType](#extension-ExtensionResponseType) |  |  |
| extension_id | [string](#string) |  |  |
| json_ui | [string](#string) |  |  |






<a name="extension-SendExtensionDataRequest"></a>

### SendExtensionDataRequest



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| extension_id | [string](#string) |  |  |
| button | [string](#string) |  |  |
| data | [SendExtensionDataRequest.DataEntry](#extension-SendExtensionDataRequest-DataEntry) | repeated |  |






<a name="extension-SendExtensionDataRequest-DataEntry"></a>

### SendExtensionDataRequest.DataEntry



| Field | Type | Label | Description |
| ----- | ---- | ----- | ----------- |
| key | [string](#string) |  |  |
| value | [string](#string) |  |  |





 


<a name="extension-ExtensionResponseType"></a>

### ExtensionResponseType


| Name | Number | Description |
| ---- | ------ | ----------- |
| NOTHING | 0 |  |
| UPDATE_UI | 1 |  |
| SHOW_DIALOG | 2 |  |
| END | 3 |  |


 

 

 



<a name="extension_extension_service-proto"></a>
<p align="right"><a href="#top">Top</a></p>

## extension/extension_service.proto


 

 

 


<a name="extension-ExtensionHostService"></a>

### ExtensionHostService


| Method Name | Request Type | Response Type | Description |
| ----------- | ------------ | ------------- | ------------|
| ListExtensions | [.hcommon.Empty](#hcommon-Empty) | [ExtensionList](#extension-ExtensionList) |  |
| Connect | [ExtensionRequest](#extension-ExtensionRequest) | [ExtensionResponse](#extension-ExtensionResponse) stream |  |
| EditExtension | [EditExtensionRequest](#extension-EditExtensionRequest) | [ExtensionActionResult](#extension-ExtensionActionResult) |  |
| SubmitForm | [SendExtensionDataRequest](#extension-SendExtensionDataRequest) | [ExtensionActionResult](#extension-ExtensionActionResult) |  |
| Close | [ExtensionRequest](#extension-ExtensionRequest) | [ExtensionActionResult](#extension-ExtensionActionResult) |  |
| GetUI | [ExtensionRequest](#extension-ExtensionRequest) | [ExtensionActionResult](#extension-ExtensionActionResult) |  |

 



## Scalar Value Types

| .proto Type | Notes | C++ | Java | Python | Go | C# | PHP | Ruby |
| ----------- | ----- | --- | ---- | ------ | -- | -- | --- | ---- |
| <a name="double" /> double |  | double | double | float | float64 | double | float | Float |
| <a name="float" /> float |  | float | float | float | float32 | float | float | Float |
| <a name="int32" /> int32 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint32 instead. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="int64" /> int64 | Uses variable-length encoding. Inefficient for encoding negative numbers – if your field is likely to have negative values, use sint64 instead. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="uint32" /> uint32 | Uses variable-length encoding. | uint32 | int | int/long | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="uint64" /> uint64 | Uses variable-length encoding. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum or Fixnum (as required) |
| <a name="sint32" /> sint32 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int32s. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sint64" /> sint64 | Uses variable-length encoding. Signed int value. These more efficiently encode negative numbers than regular int64s. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="fixed32" /> fixed32 | Always four bytes. More efficient than uint32 if values are often greater than 2^28. | uint32 | int | int | uint32 | uint | integer | Bignum or Fixnum (as required) |
| <a name="fixed64" /> fixed64 | Always eight bytes. More efficient than uint64 if values are often greater than 2^56. | uint64 | long | int/long | uint64 | ulong | integer/string | Bignum |
| <a name="sfixed32" /> sfixed32 | Always four bytes. | int32 | int | int | int32 | int | integer | Bignum or Fixnum (as required) |
| <a name="sfixed64" /> sfixed64 | Always eight bytes. | int64 | long | int/long | int64 | long | integer/string | Bignum |
| <a name="bool" /> bool |  | bool | boolean | boolean | bool | bool | boolean | TrueClass/FalseClass |
| <a name="string" /> string | A string must always contain UTF-8 encoded or 7-bit ASCII text. | string | String | str/unicode | string | string | string | String (UTF-8) |
| <a name="bytes" /> bytes | May contain any arbitrary sequence of bytes. | string | ByteString | str | []byte | ByteString | string | String (ASCII-8BIT) |

