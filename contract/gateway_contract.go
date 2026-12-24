package contract

// GatewayContractHead is what every account's gateway contract says before its tools: the gateway writes it, and apps/api holds
// the first one that a job's yes makes for Coach's tools to it.
const GatewayContractHead = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
`

// The roles the gateway's contract gives its tools' permissions to, and no other.
const (
	GatewayRole            = "gateway_agent"
	GatewaySetupReaderRole = "setup_reader"
)
