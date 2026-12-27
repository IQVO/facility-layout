"""Schemathesis hooks for scripts/contract-test.sh.

Every resource-creation POST of this service sits behind the Idempotency-Key
middleware (ADR 0019), which is enforced in every deployment now that Postgres
is the only runtime (ADR 0039). The OpenAPI document gives the parameter one
fixed `example`, so Schemathesis would send the SAME key with DIFFERENT bodies
and rightly get 422 `idempotency-key-reused`. A real client sends a fresh UUID
per logical submit; this hook does the same for every request that carries the
header. A request that deliberately omits the header (negative testing of the
required parameter) is left alone and must still be answered 400.

A key the schema forbids (negative testing) is not replaced by a UUID either: that would make the request valid
while Schemathesis still expects a refusal.
"""

import uuid

import schemathesis


HEADER = "Idempotency-Key"
# The schema of the IdempotencyKey parameter in apis/openapi.yaml limits only the length.
MAX_KEY_LENGTH = 128
# Forbidden by the schema, and still forbidden after HTTP trims the value.
FORBIDDEN_KEY = "a" * (MAX_KEY_LENGTH + 1)


def valid_key(key):
    return 1 <= len(key) <= MAX_KEY_LENGTH


@schemathesis.hook
def before_call(ctx, case, **kwargs):
    if case.headers and HEADER in case.headers:
        key = case.headers[HEADER]
        if valid_key(key):
            case.headers[HEADER] = str(uuid.uuid4())
        elif valid_key(key.strip(" \t")):
            # HTTP drops the surrounding white space, so the server would see a valid key.
            case.headers[HEADER] = FORBIDDEN_KEY
    return None
