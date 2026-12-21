# Chasm for TypeScript

`chasm-engine` is the TypeScript engine for [Chasm](../README.md), the
declarative CLI host automation state machine. It implements the
[Chasm specification](../spec/chasm_specification.md) with zero runtime
dependencies, runs in both Node.js and modern browsers (including over the Web
Serial API), and is verified against the language-neutral
[conformance suite](../spec/conformance).

> **Status:** early development. The engine passes the full conformance suite
> and includes a browser WebSerial demo under [examples/web/](examples/web/).

## Installation

From a clone of the repository (Node.js 20 or later):

```bash
cd typescript
npm install
npm run build
```

*([`chasm-engine`](https://www.npmjs.com/package/chasm-engine) is currently
registered on npm as a placeholder; the first full release is planned for
`v0.1.0`.)*

## Running a machine

Create an `Engine` with a `Machine` definition and a `Transport` (such as
`MockTransport`, `WebSerialTransport`, or your own implementation for SSH or
WebSockets):

```typescript
import {Engine, MockScripts, MockTransport, type Machine} from 'chasm-engine';

const machine: Machine = {
  name: 'cisco-show-version',
  parameters: {
    variable: [
      {name: 'username', value: 'admin'},
      {name: 'password', value: 'cisco', secret: true},
      {name: 'version', value: ''},
    ],
  },
  state: [
    {
      name: 'Start',
      send_first: '\n',
      case: [
        {regexp: 'Username:', send: '{{{V.username.Value}}}\n', goto: 'Password'},
      ],
    },
    {
      name: 'Password',
      case: [
        {regexp: 'Password:', send: '{{{V.password.Value}}}\n', goto: 'Prompt'},
      ],
    },
    {
      name: 'Prompt',
      case: [{regexp: '#', send: 'show version\n', goto: 'ShowVersion'}],
    },
    {
      name: 'ShowVersion',
      case: [
        {regexp: 'Version (?P<version>\\S+)'},
        {regexp: '#', result: 'R_SUCCESS', goto: 'End'},
      ],
    },
  ],
};

const transport = new MockTransport(MockScripts.ciscoSuccess);
const engine = new Engine(machine, transport);
const history = await engine.run();
console.log(engine.getResult(), engine.getVariables());
```

For the full API reference (types, callbacks, virtual clock, custom transports,
and Mustache templating), see [docs/TS-API.md](docs/TS-API.md).

## Conformance

The test suite runs every case in [spec/conformance](../spec/conformance)
against the TypeScript engine using deterministic virtual time (`FakeClock`).
Cases the engine does not yet pass are listed, with reasons, in
[tests/conformance/known_failures.txtpb](tests/conformance/known_failures.txtpb).
There are none.

```bash
cd typescript
npm test                 # Unit tests and full conformance suite
npm run test:conformance # Conformance suite only
```

## Browser WebSerial demo

[examples/web/](examples/web/) contains an interactive browser IDE
(`index.html`) and a compact multi-machine WebSerial runner (`compact.html`)
that talk directly to physical serial consoles from Chrome or Edge.

1. Build the browser demo bundle:

   ```bash
   cd typescript
   npm install
   npm run build:web
   ```

2. Serve the `typescript/` directory over HTTP:

   ```bash
   python3 -m http.server 8888
   ```

3. Open Chrome or Edge and visit:
   * Interactive demo: `http://localhost:8888/examples/web/index.html`
   * Compact multi-machine WebSerial runner:
     `http://localhost:8888/examples/web/compact.html`

## Development

```bash
cd typescript
npm install
npm run typecheck
npm run build
npm run build:web
npm test
```
