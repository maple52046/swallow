# Package Source Management

- Bounded context: Local Repository, as applied to a Server by the playbooks that fetch artifacts. `api-server` uses this term with the same meaning.
- Definition: Who decides where a Server's package manager, Python index, and container registries fetch from: swallow, which points them where the Site's Local Repository Mode says, or the host itself, whose own settings swallow leaves alone.
- Allowed meaning: One of two values per Server, decided when a Workflow that fetches artifacts is accepted:

  | Value | Meaning |
  | --- | --- |
  | `swallow` | The Server follows its Site: with the Local Repository serving apt, the host's other apt sources are set aside and apt, pip, uv, and the container runtimes point at the Local Repository; from the upstreams, every deb source the modules declare joins the host's own. Every Server whose OS swallow installed. |
  | `host` | The host keeps its own package sources whatever the Site's mode: every artifact comes from the upstream its module declares, swallow writes no Local Repository setting (and removes the ones an earlier run wrote), and the only apt sources it adds are the third-party ones the run's module declares and installs from, verified by their declared keys, plus those an earlier run added for software it installed. A Server still running the OS it was imported with (Server Origin `imported`, and no OS deployment by swallow since). |

  The same applies to dnf once the Local Repository serves rpm; until then a RHEL-family host's package sources are never pointed at it.
- Disallowed meaning: Not the Local Repository Mode, which is the Site's choice; this is the Server's exception to it. Not the provider's or the image's apt configuration (a provisioner's apt proxy is untouched either way). Not whether swallow installs software on the host: a `host` Server still gets the Managed Software and Platforms users deploy to it.
- Synonyms: Taking over a host's package repositories (`swallow`), in the user's words.
- Deprecated terms: None.
- Examples: "A GPU host another team installed is enrolled with its Ubuntu 22.04 kept; the Site's Local Repository mirrors only 24.04, but the host's package sources are `host`, so a Kubernetes deployment leaves its apt sources as they are and downloads k0s from GitHub." / "After swallow redeploys that host with its own OS Image, its package sources are `swallow`."
- Related terms: Local Repository, Local Repository Mode, Server Origin, Server, Managed Software.
- Change note: Added 2026-12-02 by the user's decision that swallow does not take over the package repositories of a host enrolled with its existing OS (issue #23): such a host belongs to whoever installed it, and pointing it at a Local Repository built for another OS release broke it. Taking a host over explicitly from Server detail comes later in the same issue.
