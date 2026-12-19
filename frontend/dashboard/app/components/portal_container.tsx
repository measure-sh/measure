"use client";

import { createContext, useContext } from "react";

/**
 * The DOM node where base-ui floating layers (tooltips, popovers) are
 * rendered. When `null`, they use base-ui’s default: the host document body.
 * ScaledPreview sets this to the iframe body so floating UI stays alongside its
 * trigger instead of escaping to the host page, where positioning and hover
 * tracking can break across the iframe boundary.
 */
const PortalContainerContext = createContext<HTMLElement | null>(null);

export const PortalContainerProvider = PortalContainerContext.Provider;

export function usePortalContainer(): HTMLElement | null {
  return useContext(PortalContainerContext);
}
