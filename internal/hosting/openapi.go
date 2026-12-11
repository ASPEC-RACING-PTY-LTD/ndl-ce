package hosting

// OpenAPI builds the OpenAPI 3.1 description of the integration API. It
// describes exactly the routes the control plane registers, and holds no
// credentials.
func OpenAPI(baseURL, integrationName string) map[string]any {
	ref := func(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }
	jsonBody := func(schema map[string]any) map[string]any {
		return map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": schema}}}
	}
	resp := func(desc string, schema map[string]any) map[string]any {
		r := map[string]any{"description": desc}
		if schema != nil {
			r["content"] = map[string]any{"application/json": map[string]any{"schema": schema}}
		}
		return r
	}
	errs := map[string]any{
		"401": resp("Missing, invalid, expired or revoked key (code unauthorized)", ref("Error")),
		"403": resp("Scope, address or integration not allowed (permission_denied, integration_disabled)", ref("Error")),
		"404": resp("Not found or not owned by this integration (not_found)", ref("Error")),
		"409": resp("Capacity, limit or state conflict (capacity_unavailable, limit_exceeded, conflict)", ref("Error")),
		"422": resp("Invalid request or configuration (invalid_request, invalid_configuration)", ref("Error")),
		"429": resp("Rate limited (rate_limited); see Retry-After", ref("Error")),
		"500": resp("Runtime failure (runtime_failure)", ref("Error")),
	}
	op := func(summary, scope string, extra map[string]any, ok map[string]any) map[string]any {
		responses := map[string]any{}
		for k, v := range errs {
			responses[k] = v
		}
		for k, v := range ok {
			responses[k] = v
		}
		o := map[string]any{"summary": summary, "responses": responses}
		if scope != "" {
			o["description"] = "Requires the `" + scope + "` scope."
			o["x-ndl-scope"] = scope
		}
		for k, v := range extra {
			o[k] = v
		}
		return o
	}
	ext := map[string]any{"name": "ext", "in": "path", "required": true, "description": "The external_service_id given at create", "schema": map[string]any{"type": "string", "pattern": "^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$"}}
	idem := map[string]any{"name": "Idempotency-Key", "in": "header", "required": false, "description": "Repeat a request safely: the same key returns the first task", "schema": map[string]any{"type": "string", "maxLength": 200}}
	pathQ := map[string]any{"name": "path", "in": "query", "required": false, "description": "Path inside the server folder", "schema": map[string]any{"type": "string"}}
	taskAccepted := map[string]any{
		"202": resp("Task queued", map[string]any{"type": "object", "properties": map[string]any{"task": ref("Task"), "code": map[string]any{"type": "string", "description": "approval_required when an administrator must approve first"}}}),
		"200": resp("Replayed: the Idempotency-Key was used before", map[string]any{"type": "object", "properties": map[string]any{"task": ref("Task")}}),
	}
	serverTask := func(summary, scope string) map[string]any {
		return op(summary, scope, map[string]any{"parameters": []any{ext, idem}}, taskAccepted)
	}
	res := map[string]any{"type": "object", "properties": map[string]any{
		"vcpu": map[string]any{"type": "number", "minimum": 0.1, "multipleOf": 0.1, "description": "CPU cores; fractions are a share of one core's time (0.5 is half a core)"}, "memory_mb": map[string]any{"type": "integer", "minimum": 128}, "storage_gb": map[string]any{"type": "integer", "minimum": 1},
	}}
	paths := map[string]any{
		"/ping":         map[string]any{"get": op("Check the key and see what it may do (creates nothing)", "", nil, map[string]any{"200": resp("The key works", nil)})},
		"/openapi.json": map[string]any{"get": op("This document", "", nil, map[string]any{"200": resp("OpenAPI document", nil)})},
		"/pools":        map[string]any{"get": op("Pools this integration may use, with remaining capacity", ScopeCatalogRead, nil, map[string]any{"200": resp("Pools", nil)})},
		"/templates":    map[string]any{"get": op("Every game template, with the settings it may change; you choose which to sell", ScopeCatalogRead, nil, map[string]any{"200": resp("Templates", nil)})},
		"/capacity":     map[string]any{"get": op("Quota and pool capacity", ScopeCatalogRead, nil, map[string]any{"200": resp("Capacity", nil)})},
		"/servers": map[string]any{
			"get": op("List this integration's servers", ScopeServersRead, nil, map[string]any{"200": resp("Servers", map[string]any{"type": "object", "properties": map[string]any{"items": map[string]any{"type": "array", "items": ref("Server")}}})}),
			"post": op("Create a server (idempotent per external_service_id)", ScopeServersCreate, map[string]any{
				"parameters":  []any{idem},
				"requestBody": jsonBody(ref("CreateServer")),
			}, map[string]any{
				"202": resp("Capacity reserved and provisioning queued, or (with the queue policy) waiting for capacity", map[string]any{"type": "object", "properties": map[string]any{"server": ref("Server"), "task": ref("Task"), "queued": map[string]any{"type": "boolean"}}}),
				"200": resp("Replayed: a server for this external_service_id with the same settings exists", nil),
			}),
		},
		"/servers/{ext}": map[string]any{
			"get":    op("Get a server", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Server", ref("Server"))}),
			"delete": serverTask("Destroy a server; its reservation is released once it is confirmed gone", ScopeServersDestroy),
		},
		"/servers/{ext}/status":    map[string]any{"get": op("Status only", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Status", nil)})},
		"/servers/{ext}/start":     map[string]any{"post": serverTask("Start", ScopeServersPower)},
		"/servers/{ext}/stop":      map[string]any{"post": serverTask("Stop", ScopeServersPower)},
		"/servers/{ext}/restart":   map[string]any{"post": serverTask("Restart", ScopeServersPower)},
		"/servers/{ext}/suspend":   map[string]any{"post": serverTask("Suspend (stops it; reservation, ports and data are kept)", ScopeServersSuspend)},
		"/servers/{ext}/resume":    map[string]any{"post": serverTask("Resume", ScopeServersSuspend)},
		"/servers/{ext}/reinstall": map[string]any{"post": serverTask("Reinstall the game files", ScopeServersInstall)},
		"/servers/{ext}/resize": map[string]any{"post": op("Resize vCPU, memory or disk. CPU and memory change live where possible; memory never goes below current use and the disk shrinks only while stopped. Nothing restarts the server: the task result says when a restart is needed.", ScopeServersResize, map[string]any{
			"parameters": []any{ext, idem}, "requestBody": jsonBody(res),
		}, taskAccepted)},
		"/servers/{ext}/migrate": map[string]any{"post": op("Move to another node. Not supported in this release; always answers unsupported_operation.", ScopeServersResize, map[string]any{"parameters": []any{ext}}, map[string]any{"501": resp("unsupported_operation", ref("Error"))})},
		"/servers/{ext}/configuration": map[string]any{
			"get": op("Settings the integration may change, and their values (secrets masked)", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Configuration", nil)}),
			"put": op("Change settings", ScopeServersConfig, map[string]any{"parameters": []any{ext, idem}, "requestBody": jsonBody(map[string]any{"type": "object", "properties": map[string]any{
				"configuration": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"restart":       map[string]any{"type": "boolean", "description": "Restart now so the change applies; otherwise the result reports restart_required"},
			}})}, taskAccepted),
		},
		"/servers/{ext}/usage": map[string]any{"get": op("Measured CPU, memory and disk use (null when it cannot be measured)", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Usage", nil)})},
		"/servers/{ext}/logs":  map[string]any{"get": op("Recent log lines", ScopeServersRead, map[string]any{"parameters": []any{ext, map[string]any{"name": "tail", "in": "query", "schema": map[string]any{"type": "integer", "maximum": 2000}}}}, map[string]any{"200": resp("Lines", nil)})},
		"/servers/{ext}/console": map[string]any{
			"get":  op("Recent console output", ScopeServersConsole, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Lines", nil)}),
			"post": op("Send a console command; only commands on the integration's allow list are accepted", ScopeServersConsole, map[string]any{"parameters": []any{ext}, "requestBody": jsonBody(map[string]any{"type": "object", "required": []any{"command"}, "properties": map[string]any{"command": map[string]any{"type": "string", "maxLength": 256}}})}, map[string]any{"200": resp("Sent", nil)}),
		},
		"/servers/{ext}/files": map[string]any{"get": op("List a folder inside the server folder", ScopeServersFiles, map[string]any{"parameters": []any{ext, pathQ}}, map[string]any{"200": resp("Listing", nil)})},
		"/servers/{ext}/files/content": map[string]any{
			"get": op("Read a file (up to 4 MB)", ScopeServersFiles, map[string]any{"parameters": []any{ext, pathQ}}, map[string]any{"200": map[string]any{"description": "File bytes", "content": map[string]any{"application/octet-stream": map[string]any{}}}}),
			"put": op("Write a file (up to 4 MB, raw body)", ScopeServersFiles, map[string]any{"parameters": []any{ext, pathQ}, "requestBody": map[string]any{"content": map[string]any{"application/octet-stream": map[string]any{}}}}, map[string]any{"200": resp("Written", nil)}),
		},
		"/servers/{ext}/backups": map[string]any{
			"get":  op("List backups and the allowance", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Backups", nil)}),
			"post": op("Create a backup (within the pool's per-server allowance)", ScopeServersBackup, map[string]any{"parameters": []any{ext, idem}}, taskAccepted),
		},
		"/servers/{ext}/backups/{bid}/restore": map[string]any{"post": op("Restore a backup", ScopeServersBackup, map[string]any{"parameters": []any{ext, idem, map[string]any{"name": "bid", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}}}, taskAccepted)},
		"/servers/{ext}/backups/{bid}":         map[string]any{"delete": op("Delete a backup", ScopeServersBackup, map[string]any{"parameters": []any{ext, map[string]any{"name": "bid", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}}}, map[string]any{"200": resp("Deleted", nil)})},
		"/servers/{ext}/tasks":                 map[string]any{"get": op("Tasks for a server, newest first", ScopeServersRead, map[string]any{"parameters": []any{ext}}, map[string]any{"200": resp("Tasks", nil)})},
		"/tasks/{id}":                          map[string]any{"get": op("Get a task", ScopeServersRead, map[string]any{"parameters": []any{map[string]any{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}}}}, map[string]any{"200": resp("Task", ref("Task"))})},
	}
	title := "NDL-CE Hosting Provider API"
	if integrationName != "" {
		title += ": " + integrationName
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title": title, "version": "1",
			"description": "Provision and manage game servers inside the resource pools assigned to this integration. " +
				"Authenticate with `Authorization: Bearer <integration key>`. Mutating calls are asynchronous: they return a task to poll at /tasks/{id}, " +
				"or listen for webhooks. Webhooks are signed: `X-NDL-Signature: t=<unix>,v1=<hex HMAC-SHA256 of \"<t>.<body>\" with the webhook secret>`; " +
				"reject deliveries older than 5 minutes and de-duplicate on `X-NDL-Event-Id`.",
		},
		"servers":  []any{map[string]any{"url": baseURL}},
		"security": []any{map[string]any{"bearer": []any{}}},
		"paths":    paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearer": map[string]any{"type": "http", "scheme": "bearer", "description": "Integration key (ndlh_...)"}},
			"schemas": map[string]any{
				"Error": map[string]any{"type": "object", "properties": map[string]any{"error": map[string]any{"type": "object", "properties": map[string]any{
					"code":    map[string]any{"type": "string", "enum": []any{CodeUnauthorized, CodePermission, CodeNotFound, CodeInvalidRequest, CodeInvalidConfig, CodeCapacity, CodeLimitExceeded, CodeApprovalRequired, CodeUnsupported, CodeConflict, CodeRateLimited, CodeRuntime, CodeDisabled}},
					"message": map[string]any{"type": "string"},
				}}}},
				"Resources": res,
				"CreateServer": map[string]any{"type": "object", "required": []any{"external_service_id", "pool_id", "template_id", "resources"}, "additionalProperties": false, "properties": map[string]any{
					"external_service_id": map[string]any{"type": "string", "description": "Your id for this service; unique per integration while the server exists"},
					"pool_id":             map[string]any{"type": "string"}, "template_id": map[string]any{"type": "string"},
					"name": map[string]any{"type": "string", "maxLength": 60}, "resources": map[string]any{"$ref": "#/components/schemas/Resources"},
					"configuration": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Template settings from /templates"},
					"storage":       map[string]any{"type": "string", "description": "Storage for the disk, an id from the pool's storage list; omitted takes the first with room"},
					"cpu_class": map[string]any{"type": "string", "enum": []any{"shared", "priority", "dedicated"}, "default": "shared",
						"description": "shared: a CPU ceiling; other workloads share the cores, so performance can vary. priority: the same ceiling with CPU priority, so under full load the server still gets the CPU it was sold. dedicated: pinned to whole cores no other workload can use; vcpu must be a whole number and the node needs free dedicated cores."},
				}},
				"Server": map[string]any{"type": "object", "properties": map[string]any{
					"id": map[string]any{"type": "string"}, "external_service_id": map[string]any{"type": "string"}, "pool_id": map[string]any{"type": "string"},
					"template_id": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"},
					"status":          map[string]any{"type": "string", "enum": []any{"provisioning", "installing", "running", "stopped", "suspended", "failed", "destroying", "destroyed"}},
					"resources":       map[string]any{"$ref": "#/components/schemas/Resources"},
					"restart_pending": map[string]any{"type": "boolean"}, "configuration": map[string]any{"type": "object"},
					"connection": map[string]any{"type": "object", "properties": map[string]any{"address": map[string]any{"type": "string"}, "ports": map[string]any{"type": "array"}}},
					"error":      map[string]any{"type": "string"},
				}},
				"Task": map[string]any{"type": "object", "properties": map[string]any{
					"id": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"},
					"status":    map[string]any{"type": "string", "enum": []any{"queued", "awaiting_approval", "running", "succeeded", "failed", "rejected", "cancelled"}},
					"server_id": map[string]any{"type": "string"}, "result": map[string]any{"type": "object"},
					"error": map[string]any{"type": "object", "properties": map[string]any{"code": map[string]any{"type": "string"}, "message": map[string]any{"type": "string"}}},
				}},
			},
		},
		"x-webhook-events": AllEvents,
	}
}
