import {
  clientIp,
  createRateLimiter,
  newsletterConfig,
  subscribeContact,
  verifyConfirmToken,
} from "@/app/utils/newsletter";

// Second step of the double opt-in: the confirm page posts the signed token
// here, and a valid one subscribes the email in Resend.

export const dynamic = "force-dynamic";

const isRateLimited = createRateLimiter(10, 10 * 60_000);

export async function POST(request: Request) {
  const config = newsletterConfig();
  if (!config) {
    return new Response(null, { status: 404 });
  }
  if (isRateLimited(clientIp(request) ?? "unknown")) {
    return Response.json(
      { error: "Too many attempts. Try again in a few minutes." },
      { status: 429 },
    );
  }

  let token: unknown;
  try {
    ({ token } = await request.json());
  } catch {
    return Response.json({ error: "Invalid request." }, { status: 400 });
  }

  const email = verifyConfirmToken(token, config);
  if (!email) {
    return Response.json(
      {
        error:
          "This link has expired. Subscribe again from the blog to get a new one.",
      },
      { status: 400 },
    );
  }

  if (!(await subscribeContact(email, config))) {
    return Response.json(
      { error: "We couldn't finish subscribing you. Try again later." },
      { status: 502 },
    );
  }
  return Response.json({ ok: true });
}
