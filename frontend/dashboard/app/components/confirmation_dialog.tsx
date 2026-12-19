"use client";

import { isValidElement, ReactNode } from "react";
import { Button } from "./button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "./dialog";

interface ConfirmationDialogProps {
  body: ReactNode;
  open: boolean;
  affirmativeText: string;
  cancelText: string;
  onAffirmativeAction: () => void;
  onCancelAction: () => void;
}

const ConfirmationDialog: React.FC<ConfirmationDialogProps> = ({
  body,
  open,
  affirmativeText,
  cancelText,
  onAffirmativeAction,
  onCancelAction,
}) => {
  return (
    <Dialog
      open={open}
      modal={true}
      onOpenChange={(open) => {
        if (!open) onCancelAction();
      }}
    >
      <DialogContent className="bg-background text-foreground">
        <DialogHeader>
          <DialogTitle className="font-display">Are you sure?</DialogTitle>
        </DialogHeader>
        {/* The body supplies the description element, allowing block content
            such as div, ul or p without nesting it inside a p element. */}
        {isValidElement(body) ? (
          <DialogDescription render={body} />
        ) : (
          <DialogDescription>{body}</DialogDescription>
        )}
        <DialogFooter>
          <Button variant="default" onClick={onAffirmativeAction}>
            {affirmativeText}
          </Button>
          <Button variant="outline" onClick={onCancelAction}>
            {cancelText}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};

export default ConfirmationDialog;
