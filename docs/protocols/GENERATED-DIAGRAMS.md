# Generated CPS draft diagram views

Derived only from recovered JSON models; not approval, activation, or a completeness certificate.

Source baseline: 29a2a2714bf426e642245fa445b905baaa4a36a9

SHA-256 transaction-model.json: 8c230d6579cef7a8a2f433c0d59c818b7be6deed2e180fb27003d2bd87f383c2

SHA-256 workflow-graphs.json: 8602c4ad3b22c9a8af7c6c65922b9873e7364c5cb59bfab763762ef14143afdf

## architecture

```mermaid
flowchart TD
  n_api["JSON API"]
  n_cli["CLI adapter"]
  n_domain["Domain"]
  n_econ["Pure economics"]
  n_repo["Repository contract"]
  n_service["Service"]
  n_sim["Simulator"]
  n_store["SQLite adapter"]
  n_web["Web adapter"]
  n_api -->|"calls"| n_service
  n_cli -->|"calls"| n_service
  n_service -->|"uses"| n_domain
  n_service -->|"uses"| n_repo
  n_sim -->|"uses"| n_econ
  n_store -->|"implements"| n_repo
  n_web -->|"calls"| n_service
```

```dot
digraph architecture {
  rankdir=TB;
  n_api [label="JSON API"];
  n_cli [label="CLI adapter"];
  n_domain [label="Domain"];
  n_econ [label="Pure economics"];
  n_repo [label="Repository contract"];
  n_service [label="Service"];
  n_sim [label="Simulator"];
  n_store [label="SQLite adapter"];
  n_web [label="Web adapter"];
  n_api -> n_service [label="calls"];
  n_cli -> n_service [label="calls"];
  n_service -> n_domain [label="uses"];
  n_service -> n_repo [label="uses"];
  n_sim -> n_econ [label="uses"];
  n_store -> n_repo [label="implements"];
  n_web -> n_service [label="calls"];
}
```

## controller

```mermaid
flowchart TD
  n_bound["Clamp to bounds"]
  n_delta["Calculate capped delta and deadband"]
  n_error["Return error"]
  n_freeze["Freeze unchanged memory"]
  n_guard["Block positive delta if paused or breached"]
  n_hold["Hold weight"]
  n_result["Return candidate, not activation"]
  n_sample["Check observation and cohort"]
  n_smooth["Update smoothed error and window count"]
  n_start["Validate policy/state/snapshot"]
  n_warm["Warmup check"]
  n_bound -->|"done"| n_result
  n_delta -->|"arithmetic failure"| n_error
  n_delta -->|"success"| n_guard
  n_freeze -->|"done"| n_result
  n_guard -->|"apply"| n_bound
  n_hold -->|"done"| n_result
  n_sample -->|"missing or thin"| n_freeze
  n_sample -->|"sufficient"| n_smooth
  n_smooth -->|"arithmetic failure"| n_error
  n_smooth -->|"success"| n_warm
  n_start -->|"invalid"| n_error
  n_start -->|"valid"| n_sample
  n_warm -->|"ready"| n_delta
  n_warm -->|"warming"| n_hold
```

```dot
digraph controller {
  rankdir=TB;
  n_bound [label="Clamp to bounds"];
  n_delta [label="Calculate capped delta and deadband"];
  n_error [label="Return error"];
  n_freeze [label="Freeze unchanged memory"];
  n_guard [label="Block positive delta if paused or breached"];
  n_hold [label="Hold weight"];
  n_result [label="Return candidate, not activation"];
  n_sample [label="Check observation and cohort"];
  n_smooth [label="Update smoothed error and window count"];
  n_start [label="Validate policy/state/snapshot"];
  n_warm [label="Warmup check"];
  n_bound -> n_result [label="done"];
  n_delta -> n_error [label="arithmetic failure"];
  n_delta -> n_guard [label="success"];
  n_freeze -> n_result [label="done"];
  n_guard -> n_bound [label="apply"];
  n_hold -> n_result [label="done"];
  n_sample -> n_freeze [label="missing or thin"];
  n_sample -> n_smooth [label="sufficient"];
  n_smooth -> n_error [label="arithmetic failure"];
  n_smooth -> n_warm [label="success"];
  n_start -> n_error [label="invalid"];
  n_start -> n_sample [label="valid"];
  n_warm -> n_delta [label="ready"];
  n_warm -> n_hold [label="warming"];
}
```

## settlement

```mermaid
flowchart TD
  n_audit["Audit and retry record"]
  n_commit["Commit"]
  n_post["Atomic entries, balances and status"]
  n_rollback["Rollback"]
  n_start["Authorized command"]
  n_validate["Validate live authority, state and capacity"]
  n_audit -->|"success"| n_commit
  n_audit -->|"error"| n_rollback
  n_post -->|"success"| n_audit
  n_post -->|"error"| n_rollback
  n_start -->|"begin write unit"| n_validate
  n_validate -->|"valid"| n_post
  n_validate -->|"refused"| n_rollback
```

```dot
digraph settlement {
  rankdir=TB;
  n_audit [label="Audit and retry record"];
  n_commit [label="Commit"];
  n_post [label="Atomic entries, balances and status"];
  n_rollback [label="Rollback"];
  n_start [label="Authorized command"];
  n_validate [label="Validate live authority, state and capacity"];
  n_audit -> n_commit [label="success"];
  n_audit -> n_rollback [label="error"];
  n_post -> n_audit [label="success"];
  n_post -> n_rollback [label="error"];
  n_start -> n_validate [label="begin write unit"];
  n_validate -> n_post [label="valid"];
  n_validate -> n_rollback [label="refused"];
}
```

## transaction

```mermaid
flowchart TD
  n_cancelled["cancelled (terminal)"]
  n_completed["completed"]
  n_declined["declined (terminal)"]
  n_disputed["disputed"]
  n_expired["expired (terminal)"]
  n_none["none (initial)"]
  n_proposed["proposed"]
  n_reversed["reversed (terminal)"]
  n_completed -->|"open_dispute / none"| n_disputed
  n_completed -->|"full_reversal / compensate"| n_reversed
  n_disputed -->|"resolve_without_full_reversal / conditional_compensate"| n_completed
  n_disputed -->|"full_upheld_reversal / compensate"| n_reversed
  n_none -->|"propose / reserve"| n_proposed
  n_proposed -->|"admin_or_departure_cancel / release"| n_cancelled
  n_proposed -->|"withdraw / release"| n_cancelled
  n_proposed -->|"accept / atomic_post"| n_completed
  n_proposed -->|"decline / release"| n_declined
  n_proposed -->|"expire / release"| n_expired
```

```dot
digraph transaction {
  rankdir=TB;
  n_cancelled [label="cancelled (terminal)"];
  n_completed [label="completed"];
  n_declined [label="declined (terminal)"];
  n_disputed [label="disputed"];
  n_expired [label="expired (terminal)"];
  n_none [label="none (initial)"];
  n_proposed [label="proposed"];
  n_reversed [label="reversed (terminal)"];
  n_completed -> n_disputed [label="open_dispute / none"];
  n_completed -> n_reversed [label="full_reversal / compensate"];
  n_disputed -> n_completed [label="resolve_without_full_reversal / conditional_compensate"];
  n_disputed -> n_reversed [label="full_upheld_reversal / compensate"];
  n_none -> n_proposed [label="propose / reserve"];
  n_proposed -> n_cancelled [label="admin_or_departure_cancel / release"];
  n_proposed -> n_cancelled [label="withdraw / release"];
  n_proposed -> n_completed [label="accept / atomic_post"];
  n_proposed -> n_declined [label="decline / release"];
  n_proposed -> n_expired [label="expire / release"];
}
```

