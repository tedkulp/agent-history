# Agent History

Gathers coding-agent conversation history from many machines into one place to browse and search.

## Language

**Hub**:
A server that stores collected history and serves the web interface. Each Collector ships to exactly one Hub.
_Avoid_: server, backend

**Collector**:
The program installed on each desktop that reads local history from every Source and ships it to the Hub.
_Avoid_: client, agent, daemon

**Machine**:
A desktop running a Collector, identified by a stable ID and labelled by its hostname.
_Avoid_: host, device, client

**Source**:
A supported coding tool whose history is collected: Claude Code, Codex, oh-my-pi, opencode, or Hermes Agent.
_Avoid_: agent, tool, provider

**Session**:
One conversation in one Source on one Machine.
_Avoid_: agent, chat, thread

**Project**:
The working directory a Session started in, on one Machine. Sessions started in the home directory or a temp directory belong to no Project.
_Avoid_: repo, workspace

**Child Session**:
A Session spawned by a Tool call in another Session, reached through that parent rather than listed on its own.
_Avoid_: sub-agent, sidechain

**Transcript**:
The ordered Messages of a Session, following its latest branch only.

**Message**:
One turn in a Transcript, by the user, the assistant, or a tool, made of ordered Parts.
_Avoid_: event, entry

**Part**:
One typed piece of a Message: text, thinking, Tool call, image, attachment, marker, or unknown.
_Avoid_: block, item

**Housekeeping command**:
A slash command that manages the Source itself rather than asking for work, such as clearing, resuming, compacting, or switching model. It never becomes a Session's title.
_Avoid_: built-in command, system command

**Tool call**:
A tool request together with its result, treated as one unit.

**Usage**:
The token counts a Source reports for its assistant Messages: input, output, cache read, cache write, and reasoning. A Session's Usage is the sum over its Transcript, so tokens spent on abandoned branches are not counted.
_Avoid_: cost, spend, metrics

**Hit**:
A Message or Session title that matches a search. A search lists the matching Sessions, each with its Hits.
_Avoid_: match, result

**Raw record**:
The Source's original on-disk data for a Session, kept verbatim alongside the parsed Transcript: one Source file, or one Session's rows for a database-backed Source. When its content is rewritten rather than appended to, the earlier content is kept as a superseded version.

**Record key**:
The stable name of a Raw record within its Source on one Machine. It stays the same when the Source compresses or archives the underlying file.
_Avoid_: path, filename

**Layout**:
One way a Source stores its history on disk, such as opencode's per-file JSON tree or its database. A Source can have several Layouts on one Machine at once.
_Avoid_: era, format, backend

**Parse warning**:
Something in a Raw record the Hub didn't fully understand while still producing a Transcript: an unknown type, an unreadable line, a missing field, or an orphaned reference. Distinct from a parse failure, where no Transcript is produced.
_Avoid_: error, drift

**Re-parse**:
Parsing a Session again from its kept Raw records because a parser changed or someone asked for it, not because new data arrived. It runs behind live parsing.
_Avoid_: rebuild, reindex

## Relationships

- A **Machine** runs exactly one **Collector**
- A **Collector** ships to exactly one **Hub**; a **Hub** receives from one or more **Collectors**
- A **Collector** reads from zero or more **Sources** installed on its **Machine**
- A **Session** belongs to exactly one **Source** and one **Machine**
- A **Session** has one **Transcript** and one or more **Raw records**
- A **Raw record** is identified by (**Machine**, **Source**, **Record key**)
- A **Raw record** is found through exactly one **Layout** of its **Source**; when two **Layouts** hold the same **Session**, only the higher-ranked one is parsed
- A **Session** has zero or more **Parse warnings** from its latest parse
- A **Project** belongs to exactly one **Machine**; the same path on two Machines is two **Projects**
- A **Session** belongs to at most one **Project**, fixed by where it started
- A **Child Session** has exactly one parent **Session** and is spawned by one **Tool call** in it
- A **Session** has one **Usage**, counted once even when it is a **Child Session**
- A **Hit** belongs to exactly one **Session**; a search ranks each **Session** by its best **Hit**
- A **Transcript** has one or more **Messages**; a **Message** has one or more **Parts**

## Flagged ambiguities

- "agent" was used for the coding tool, a running session, and the desktop program. Resolved: **Source**, **Session**, and **Collector** respectively.
- "client" could mean the desktop program or the browser. Resolved: **Collector**.
- Sources call sub-agent runs "sidechains", "sub-agents", or child sessions. Resolved: **Child Session**.
- Hermes Agent's `sessions.source` column names where a Session was started (`cli`, `desktop`, `telegram`, `subagent`, …), not a **Source**. Resolved: call it the **Hermes entry point**.
