# Specification changelog

This file records changes to the Chasm specification
(`chasm_specification.md`), the schema (`proto/`) and the conformance suite
(`conformance/`). These are versioned together, with Git tags of the form
`spec/vX.Y.Z`.

## Unreleased (1.0.0)

The first public version. Compared with the internal engine from which Chasm
originates, it settles the following:

### Schema

*   The schema is wire- and name-compatible with the internal schema
    (`start_state`, `send_first`, `Parameters.variable` = 6,
    `CaseMatchEvent.sequence_number` = 5, `Machine.runtime` = 6). The unused
    restart and resume fields are reserved.
*   `Runtime` adds `result`, `result_message` and `state_attempts`.
*   `State.max_attempts` (with the `S_MAX_ATTEMPTS` signal) replaces the former
    `Case.max_attempts`.
*   Files use `enum_type = CLOSED` and `utf8_validation = NONE`, as device
    output need not be valid UTF-8.

### Behaviour

*   The state timer restarts only when a case matches. Unmatched input does not
    restart it, so `timeout_ms` is not an inactivity timeout.
*   A case with `flush: true` also discards data still in flight from the
    transport.
*   States without their own `timeout_ms` use `default_timeout_ms`. The
    defaults are 10 seconds (state) and 5 minutes (global).
*   External cancellation raises `S_CANCEL` (implicit handler: `R_CANCELLED`).
*   Secrets are redacted from the history using their runtime values,
    including from the machine attached to it (its parameters and
    `Machine.runtime`).

### Validation

*   State names must be unique.
*   Named capture groups, and `V.<name>` template references, must refer to
    declared variables.
*   Each state's `timeout_ms`, and any static `set_timeout_ms`, must be less
    than the global timeout.

### Conformance

*   Adds the conformance suite: the case schema
    (`conformance/proto/chasm/conformance/v1/conformance.proto`) and the
    initial cases.
