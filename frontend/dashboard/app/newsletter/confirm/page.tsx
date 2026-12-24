import Image from "next/image";
import type { Metadata } from "next";
import { Suspense } from "react";
import ConfirmSubscription from "./confirm_subscription";

export const metadata: Metadata = {
  title: "Confirm your subscription",
  robots: { index: false, follow: false },
};

export default function Page() {
  return (
    <div className="bg-background text-foreground flex min-h-screen flex-col items-center justify-center px-4 sm:px-6 lg:px-8">
      <main className="w-full max-w-100 space-y-6">
        <div className="flex justify-center pb-4">
          <Image
            src="/images/measure_logo_horizontal_black.svg"
            width={200}
            height={80}
            alt="Measure logo"
            className="dark:hidden"
          />
          <Image
            src="/images/measure_logo_horizontal_white.svg"
            width={200}
            height={80}
            alt="Measure logo"
            className="hidden dark:block"
          />
        </div>
        {/* useSearchParams needs a Suspense boundary on a static page. */}
        <Suspense>
          <ConfirmSubscription />
        </Suspense>
      </main>
    </div>
  );
}
