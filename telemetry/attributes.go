package telemetry

import "go.opentelemetry.io/otel/attribute"

// den's own span attributes. The GenAI, HTTP and server ones come from the
// OpenTelemetry semantic conventions (package semconv).
const (
	Invocation = attribute.Key("den.invocation") // what a POST /invocations carried: turn, control, call_result, call_file or skill
	Refusal    = attribute.Key("den.refusal")    // the code a request was refused with

	TurnID  = attribute.Key("den.turn.id")
	Harness = attribute.Key("den.turn.harness") // the harness's version, as on the turn's assistant messages
	Stop    = attribute.Key("den.turn.stop")
	Skills  = attribute.Key("den.turn.skills")  // how many skills the turn names
	Plugins = attribute.Key("den.turn.plugins") // how many plugins the turn names
	Sources = attribute.Key("den.turn.sources") // how many tool sources the turn sends
	Memory  = attribute.Key("den.turn.memory")  // how many memory notes the newest user message has

	ChosenSkills = attribute.Key("den.turn.chosen_skills") // how many skills the newest user message chose
	// PluginContext is how many bytes of the plugins' context the system
	// prompt has.
	PluginContext = attribute.Key("den.turn.plugin_context_bytes")

	Effort = attribute.Key("den.model.effort") // the reasoning_effort a model call asked for

	RateLimitWait = attribute.Key("den.model.rate_limit_wait") // seconds the turn waits out the gateway's rate limit

	ToolFailed = attribute.Key("den.tool.failed") // the model read the call's result as an error
	Source     = attribute.Key("den.tool.source") // a caller's tool's source
	Pending    = attribute.Key("den.call.pending")
	Background = attribute.Key("den.call.background") // the call's result comes after the answer
	Declined   = attribute.Key("den.call.declined")   // a person said no to the call
	Awaiting   = attribute.Key("den.call.awaiting")   // the call waits for a person, whose decision comes later
	Paused     = attribute.Key("den.call.paused")     // the turn paused before the call's result came
	Files      = attribute.Key("den.call.files")      // how many workspace files the call's input gives the caller
	FileBytes  = attribute.Key("den.call.file_bytes") // their bytes, as the caller downloads them

	Attachments     = attribute.Key("den.attachments")      // how many files a turn or a call result attaches
	Decisions       = attribute.Key("den.decisions")        // how many decisions on awaiting calls a turn or a steer brings
	AttachmentBytes = attribute.Key("den.attachment.bytes") // the bytes of one, as fetched

	CompactTokens     = attribute.Key("den.compact.tokens")      // how large the request was estimated when it was compacted
	CompactKeep       = attribute.Key("den.compact.keep")        // how many messages the compaction kept as they were
	CompactSkills     = attribute.Key("den.compact.skills")      // how many loaded skills it names
	CompactAsked      = attribute.Key("den.compact.asked")       // the turn asked for the compaction, rather than the history reaching its limit
	CompactFocusBytes = attribute.Key("den.compact.focus_bytes") // how long the focus the turn gave the summary is
	CompactRefused    = attribute.Key("den.compact.refused")     // the provider refused the request as too long for the model's window, so the loop compacted
	CompactCleared    = attribute.Key("den.compact.cleared")     // how many tool results and inputs were cleared so the summary request fit
	CompactMidTurn    = attribute.Key("den.compact.mid_turn")    // the history ended with tool results: the model was in the middle of its work

	AsideQuestionBytes = attribute.Key("den.aside.question_bytes") // how long a question asked aside is
	AsideRunning       = attribute.Key("den.aside.running")        // how many jobs, background calls and subagents still ran when it was asked
	AsideMidStep       = attribute.Key("den.aside.mid_step")       // it was asked while a step's calls ran

	JobNumber = attribute.Key("den.job.number") // a bash job's number in its turn
	JobMoved  = attribute.Key("den.job.moved")  // the command outlasted its timeout, rather than being started in the background
	JobKilled = attribute.Key("den.job.killed") // the turn ended before the job did
	JobCount  = attribute.Key("den.job.count")  // how many bash jobs are running

	SkillName     = attribute.Key("den.skill.name")
	SkillDigest   = attribute.Key("den.skill.digest")
	BundleBytes   = attribute.Key("den.skill.bundle_bytes")
	UnpackedBytes = attribute.Key("den.skill.unpacked_bytes")
	SkillCached   = attribute.Key("den.skill.cached") // the runtime had the bundle, so the caller was not asked for it

	PluginName   = attribute.Key("den.plugin.name")
	PluginDigest = attribute.Key("den.plugin.digest")
	PluginCached = attribute.Key("den.plugin.cached") // the runtime had the bundle, so the caller was not asked for it

	EgressHost     = attribute.Key("den.egress.host")
	EgressPort     = attribute.Key("den.egress.port")
	EgressVerdict  = attribute.Key("den.egress.verdict") // listed, asked, declined or refused
	EgressSent     = attribute.Key("den.egress.bytes_sent")
	EgressReceived = attribute.Key("den.egress.bytes_received")
	EgressHosts    = attribute.Key("den.turn.egress_hosts")   // how many hosts the turn allows
	Secrets        = attribute.Key("den.turn.secrets")        // how many secrets the turn's sandbox holds; never their names or values
	SecretsHidden  = attribute.Key("den.turn.secrets_hidden") // how many times a secret was masked in what the model read

	GuardChecks    = attribute.Key("den.turn.guard_checks")   // how many texts the caller's guardrails checked
	GuardWithheld  = attribute.Key("den.turn.guard_withheld") // how many of them were withheld: declined, or the check failed
	GuardTextBytes = attribute.Key("den.guard.text_bytes")    // how long the text a check reads is
	GuardVerdict   = attribute.Key("den.guard.verdict")       // kept, replaced, withheld or failed
	GuardSecrets   = attribute.Key("den.guard.secrets")       // how many values the answer named to hide

	SubagentSteers  = attribute.Key("den.subagent.steers")  // how many messages agent-steer added to a subagent's task
	SubagentStopped = attribute.Key("den.subagent.stopped") // agent-stop ended the subagent
	SubagentFork    = attribute.Key("den.subagent.fork")    // the subagent read the turn so far before its task

	Restore        = attribute.Key("den.workspace.restore") // local, download or new
	WorkspaceBytes = attribute.Key("den.workspace.bytes")   // as stored, compressed

	WorkspaceLocalBytes = attribute.Key("den.workspace.local_bytes") // a local copy's file content, as last measured
	WorkspaceCacheBytes = attribute.Key("den.workspace.cache_bytes") // all local copies together, once brought within the cap
)
