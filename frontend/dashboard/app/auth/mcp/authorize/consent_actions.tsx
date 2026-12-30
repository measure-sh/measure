"use client";

import {
  GitHubSignInButton,
  GoogleSignInButton,
} from "@/app/components/auth/sign_in_buttons";
import { Button } from "@/app/components/button";
import { useState } from "react";
import { type McpParams } from "../params";

const consentAction = "/auth/mcp/consent";

function Fields({ params, decision }: { params: McpParams; decision: string }) {
  return (
    <>
      {Object.entries(params).map(([name, value]) => (
        <input key={name} type="hidden" name={name} value={value} />
      ))}
      <input type="hidden" name="decision" value={decision} />
    </>
  );
}

function ProviderForm(props: {
  params: McpParams;
  provider: string;
  children: React.ReactNode;
}) {
  return (
    <form method="post" action={consentAction}>
      <Fields params={props.params} decision="allow" />
      <input type="hidden" name="provider" value={props.provider} />
      {props.children}
    </form>
  );
}

export default function ConsentActions({ params }: { params: McpParams }) {
  const [allowed, setAllowed] = useState(false);

  if (allowed) {
    return (
      <div className="space-y-6">
        <ProviderForm params={params} provider="google">
          <GoogleSignInButton type="submit" />
        </ProviderForm>
        <ProviderForm params={params} provider="github">
          <GitHubSignInButton type="submit" />
        </ProviderForm>
      </div>
    );
  }
  return (
    <div className="grid grid-cols-2 gap-4">
      <Button
        type="button"
        variant="outline"
        size="lg"
        className="w-full font-display border-2 border-border"
        onClick={() => setAllowed(true)}
      >
        Allow
      </Button>
      <form method="post" action={consentAction} className="w-full">
        <Fields params={params} decision="deny" />
        <Button
          type="submit"
          variant="outline"
          size="lg"
          className="w-full font-display border-2 border-border"
        >
          Deny
        </Button>
      </form>
    </div>
  );
}
