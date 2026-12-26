package domain

// The values of the Analytics Job Protocol that a create sends and every status answer of the job repeats.
const (
	InputHashSpecification = "TRADING_ANALYTICS_INPUT_HASH_V1"
	ResultDeliveryPolicy   = "ANALYTICS_RESULT_DELIVERY_V1"
	ResultTransportMode    = "SINGLE_RESOURCE"
)

// The values of a delivered Analytics result that this service can receive. V1 is not supported (ADR-107).
const (
	ResultSchemaVersion     = "TRADING_ANALYTICS_RESULT_SCHEMA_V2"
	ResultHashSpecification = "TRADING_ANALYTICS_RESULT_HASH_V2"
	ResultMediaType         = "application/vnd.refinvest.trading-analytics+json"
	ResultContentEncoding   = "identity"
)
