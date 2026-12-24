import {
  clientIp,
  createRateLimiter,
  newsletterConfig,
  normalizeEmail,
  sendConfirmEmail,
  verifyTurnstile,
} from "@/app/utils/newsletter";

// First step of the double opt-in: check the visitor is human, then email
// them a confirm link. Lives under /newsletter because proxy.ts forwards
// /api/* to the backend. See app/utils/newsletter.ts for the whole flow.

export const dynamic = "force-dynamic";

const isRateLimited = createRateLimiter(5, 10 * 60_000);

/**
 * Probe: 200 with the Turnstile site key when the newsletter is configured,
 * 404 otherwise. The form renders only after a 200.
 */
export async function GET() {
  const config = newsletterConfig();
  if (!config) {
    return new Response(null, { status: 404 });
  }
  return Response.json(
    { turnstileSiteKey: config.turnstileSiteKey },
    { headers: { "Cache-Control": "no-store" } },
  );
}

export async function POST(request: Request) {
  const config = newsletterConfig();
  if (!config) {
    return new Response(null, { status: 404 });
  }
  const ip = clientIp(request);
  if (isRateLimited(ip ?? "unknown")) {
    return Response.json(
      { error: "Too many attempts. Try again in a few minutes." },
      { status: 429 },
    );
  }

  let body: Record<string, unknown>;
  try {
    body = await request.json();
  } catch {
    return Response.json({ error: "Invalid request." }, { status: 400 });
  }

  // A hidden field people never see. Bots that fill every input fill it
  // too; tell them it worked and send nothing.
  if (typeof body.website === "string" && body.website !== "") {
    return Response.json({ ok: true });
  }

  const email = normalizeEmail(body.email);
  if (!email) {
    return Response.json(
      { error: "Enter a valid email address." },
      { status: 400 },
    );
  }

  if (!(await verifyTurnstile(body.turnstileToken, ip, config))) {
    return Response.json(
      { error: "We couldn't verify you're human. Refresh and try again." },
      { status: 403 },
    );
  }

  if (!(await sendConfirmEmail(email, config))) {
    return Response.json(
      { error: "We couldn't send the confirmation email. Try again later." },
      { status: 502 },
    );
  }
  // The same answer whether or not the address is already subscribed, so
  // the form can't be used to check who is on the list.
  return Response.json({ ok: true });
}
