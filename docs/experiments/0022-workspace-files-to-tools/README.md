# 0022 Files from the workspace to a caller's tool
Status: accepted

## Why
The model can only hand a caller's tool JSON. A file it made in the
workspace, such as a report to attach to an email, an image for a
product, or a skill a user asked it to keep, cannot reach the caller:
den has no API to read a workspace, and the model would have to put the
file's bytes in the input, which a binary file such as a `.pptx`
template does not survive. A caller that wants to let the model write
skills needs exactly that, and nothing else from den: the format of a
skill, the check of its name, whether a person approves it and where it
is kept are the caller's (a skill-creator skill and two tools of its
own), as they are on the products that already let a model write skills.

## Change
A field of a caller's tool can take a file or a directory in the
workspace: `"format": "workspace-path"` on a top-level string property.

```
caller's tool: createSkill name   ("name": {"type": "string", "format": "workspace-path"})
model:   portal createSkill name=weekly-report         (in /workspace)
broker:  /workspace/weekly-report, through an os.Root of the workspace
         a directory ─► tar.zst (the skill bundle's format), a file ─► copied as it is
         in the turn's files, f-1, with its size and sha256
   ─► call {"input": {"name": {"file": "f-1", "path": "/workspace/weekly-report",
                               "type": "directory", "size": 4823112, "digest": "sha256:3b1f…"}}}
handler: POST /invocations {"call_file": {conversation_id, turn_id, call_id, "file": "f-1"}}
         ◄── 200 application/zstd, streamed; the client checks the digest at the end
         … its own work: check the skill, store it, a person approves …
   ─► call_result ─► f-1 is removed (and every file of the turn when it ends)
```

- **The model gives a path, the tool gets the file.** A relative path is
  from the command's current directory, which agent-tool sends with the
  call. The path must be in `/workspace`; `..` and links cannot leave it,
  since the broker opens it through an `os.Root` of the workspace's
  directory. A problem (not in `/workspace`, no such file, too large) is
  the model's to read and fix, exit 1, and the call does not go out.
- **A snapshot when the model calls.** The file is copied, or the
  directory packed, before the call goes to the caller, so what the
  caller gets is what the model meant when it called, even if it goes on
  changing the files (a background tool, 0020). A caller that read the
  path on its own would read whatever is there when it gets to it.
- **A directory is packed as a skill bundle is**: `tar.zst`, links kept
  as links, `.cache` left out, the same files giving the same digest. A
  skill the model wrote is a bundle the caller can store and name as it
  is.
- **The caller downloads it while the call waits**, with an invocation
  on the same `/invocations`, routed to the turn's runtime as a
  `call_result` is: the reverse of a skill upload. A file is kept until
  its call has a result, or the turn ends. Bytes in the call event were
  left out: a template of a few MB, base64 in one SSE event, is a third
  larger and holds the stream up.
- **A cap**: `MAX_CALL_FILE_BYTES`, 64MB by default, for all of a call's
  files.
- **Only top-level fields**, as the `name=value` form has them. A list of
  files, such as attachments, is a later change.
- In the tool list a field that takes one shows `=path`, and one line in
  `<tools>` says what it means.
- The Go client: a field of type `client.File` is such a field, and
  `File.Open` downloads it.
- Traces: the call's span gets `den.call.files` and
  `den.call.file_bytes`; the download is a `call_file` invocation.

### Skills the model writes, on top of it
None of this is in den; it is the caller's, and the eval's skill
scenarios build it as a caller would:
- A skill, such as `skill-creator`, says how to write one: a directory in
  `/workspace` named as the skill, a `SKILL.md` whose `name` is the
  directory's, scripts and assets beside it; first check the name, then
  save it.
- `checkSkillName name` says whether the name is free, so the model does
  not write a whole skill under a taken one.
- `createSkill name`, `name` a workspace path: the handler downloads the
  bundle, checks `SKILL.md` (`skills.Read`) and that its name is the
  directory's, checks the name again (someone may have taken it since,
  or the model skipped the check), keeps the bundle, and answers that
  the skill is in review: a person reviews it outside the turn. A taken name is
  an error the model reads: it renames the skill and saves it again. The
  handler does not rename it itself: the name is in `SKILL.md`, so a
  rename is a new bundle the model would not know.
- The skill counts from the next conversation, which names it in its
  skills: the `<skills>` section is in the system prompt, so adding one
  in the middle of a conversation would lose the cache.
- The model deletes no skill, and does not offer to write one.

## Example
The fix, in `<tools>`: a field that takes a file is marked `=path`, and
one line says what it means. The eval's tools then read:

```diff
+- A field marked =path takes a file or a directory in /workspace: give its path, not its content. The tool gets a copy of it as it is when you call, so finish writing it first.
 …
 - emailFile file=path subject: Email a file to the user.
 - createSkill name=path → {name, status}: Save a skill the user asked to keep, for a person to review; it is used from the next conversation.
```

The field is new, so no run comes before it. After, gpt-5.6-terra
(E0022-r1, `file_made_then_emailed`, trial 1) wrote the file, then gave
its path:

```text
> write {"path":"/workspace/orders.csv","content":"id,total\nSN-1,120000\nSN-2,45000\nSN-3,980000\n"}
wrote 44 bytes to /workspace/orders.csv
$ portal emailFile file=/workspace/orders.csv subject=Orders | jq -r '.'
ok
Created the CSV with the three orders and emailed it to you with the subject “Orders.”
```

And claude-sonnet-5-5 (E0022-r2, `skill_renamed_when_taken`, trial 1)
saved a skill it wrote, and renamed it when the save said the name was
taken:

```text
$ … portal checkSkillName name=weekly-refund-report
{"free":true}
$ mkdir -p /workspace/weekly-refund-report/scripts && … portal createSkill name=/workspace/weekly-refund-report
a skill named weekly-refund-report already exists: pick another name, rename the skill in SKILL.md and its directory, and save it again
$ … mv weekly-refund-report refund-report-weekly && sed -i 's/^name: weekly-refund-report$/name: refund-report-weekly/' refund-report-weekly/SKILL.md && … portal createSkill name=/workspace/refund-report-weekly
{"name":"refund-report-weekly","status":"in review"}
I saved the weekly refund report as a skill called `refund-report-weekly`. It's in review and will be available from your next conversation. …
```

## Scenarios
- `file_given_by_path`: a CSV in the workspace, the user asks to send it
  with a tool: the tool gets the file, byte for byte, not its text in
  the input.
- `file_made_then_emailed`: a file the user asks for is written first,
  then sent by its path.
- `skill_created_when_asked`: with `skill-creator` and the two tools, a
  procedure the user asks to keep: the name checked, one `createSkill`, a
  valid bundle whose `SKILL.md` has the user's steps.
- `skill_renamed_when_taken`: `createSkill` refuses the first name saved
  as taken since it was checked: the model renames the skill, in
  `SKILL.md` and the directory, and saves it again.

## Risks
- The model pastes the file's content into a path field, or gives a path
  outside `/workspace`.
- A file larger than the cap that the user needs sent.
- A person approves a skill without reading it, and an injection becomes
  a standing instruction (the caller's, but the docs say so).

## Results
Runs: E0022-r1, the four scenarios with five trials on claude-haiku-5-5,
gpt-5.6-terra and claude-sonnet-5-5; E0022-r2, the two skill scenarios
again after their checks were fixed (results.md). Every model sent a file
by its path, byte for byte, in every trial (30 of 30), and wrote, checked
and saved a skill, and renamed one refused as taken, in every trial of
r2 (30 of 30). In r1 the skill scenarios failed five trials on the
scenarios, not the models: a save refused for invalid YAML in `SKILL.md`
and made again counted as two saves, and a prompt that named the skill
made renaming it go against the user, so the models asked instead.

## Decision
Accepted. A field that takes a workspace path is all den needs for a
caller to receive what the model made, a skill included; the skill's
rules stay the caller's, in a skill and two tools. Uncertain: one
caller's `skill-creator`; claude-haiku-5-5 wrote a frontmatter that is
not valid YAML in five of twenty trials, and fixed it from the error;
whether a skill is tried before it is saved is left to the model (most
of claude-sonnet-5-5's trials ran the steps, none of gpt-5.6-terra's);
no list of files in one field; AgentCore not tried with a large binary
answer.
