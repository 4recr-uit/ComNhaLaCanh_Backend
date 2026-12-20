# Authentication contract — Google login and sessions

`openapi.yaml` is the wire contract. `auth-v1.json` contains synthetic request/response
examples consumed by Go model tests and Android MockWebServer tests. `auth-policy.json`
checks Unicode code point limits and email normalization in both implementations.

The canonical files live here. Android keeps identical copies in
`app/src/test/resources/contracts/` so each repository can build independently.
When changing the contract, update both copies and run:

```powershell
python -m pip install -r scripts/requirements-contract.txt
python scripts/validate_auth_contract.py --android ../ComNhaLaCanh
```

Google challenge/login, refresh, logout and me are implemented with PostgreSQL.
Email registration/login contracts now describe direct account creation and shared sessions;
their handlers are the next implementation milestone. Email verification/OTP operations
were removed. See [AUTH_GOOGLE.md](../docs/AUTH_GOOGLE.md).
The Google token in the fixture is synthetic; only tests replace the external verifier.
Runtime never accepts a mock token and has no in-memory authentication fallback.

## Email verification proposal (not in current scope)

- Email summary, six-digit input, confirm button, resend button and back/change-email action.
- Deadline-based countdown survives recreation; password/OTP are not saved.
- A single pending operation disables duplicate submits; requests can be cancelled.
- Wrong/expired code shows a generic inline error; 429 uses Retry-After.
- Mail/network failure preserves the pending registration and exposes retry.
- Verification returns to Login with email populated, never directly authenticates the app.

The stored hash implementation currently enforces length/resource bounds. A production
common-password blocklist, registration challenge service, mail sender and throttling
must be added before exposing register/login handlers in milestones 3–4.
