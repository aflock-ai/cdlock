// POST /api/journey: the shared TestifySec journey relay (journey-relay.generated.js,
// generated in judge from site/marketing/relay.ts) for cdlock.dev. Modelled on
// pushgate.dev's handleJourney (judge jade/factory/edge/git/journey.js).
//
// The relay checks the host, the same-origin headers, the consent rule, the
// body shape and the key, then hands the event to salespot. The SALESPOT
// service binding (wrangler.jsonc, entrypoint CdlockProducer) is the
// permission: salespot signs with its own key, so this Worker holds none. The
// relay refuses to run without a key and always signs, so it is given a
// placeholder and the signature it makes with it is dropped before the call.
// Neither leaves this Worker. Unbound (local dev), the relay gets no key and
// answers 503. Pages never wait on this: the runtime posts in the background.
import { journeyRelay } from './journey-relay.generated.js';

export const JOURNEY_RELAY_PATH = '/api/journey';
export const PROPERTY = 'cdlock.dev';

export function handleJourney(request, env) {
  if (typeof env?.SALESPOT?.fetch !== 'function') {
    return journeyRelay(request, { SALESPOT_JOURNEY_HMAC_KEY: '' }, PROPERTY);
  }
  const unsigned = (target, init) => {
    const { 'X-Ingest-Signature': _signature, ...headers } = init.headers;
    return env.SALESPOT.fetch(target, { ...init, headers });
  };
  return journeyRelay(request, { SALESPOT_JOURNEY_HMAC_KEY: 'via-service-binding' }, PROPERTY, unsigned);
}
