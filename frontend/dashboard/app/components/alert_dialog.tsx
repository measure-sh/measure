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

interface AlertDialogProps {
  title: string;
  body: ReactNode;
  open: boolean;
  affirmativeText: string;
  onAffirmativeAction: () => void;
}

const AlertDialog: React.FC<AlertDialogProps> = ({
  title,
  body,
  open,
  affirmativeText,
  onAffirmativeAction,
}) => {
  return (
    <Dialog open={open} modal={true} onOpenChange={onAffirmativeAction}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="font-display">{title}</DialogTitle>
        </DialogHeader>
        {/* The body supplies the description element, allowing block content
            such as div, ul or p without nesting it inside a p element. */}
        {isValidElement(body) ? (
          <DialogDescription render={body} />
        ) : (
          <DialogDescription>{body}</DialogDescription>
        )}
        <DialogFooter>
          <Button
            variant="outline"
            className="font-display border border-black select-none"
            onClick={onAffirmativeAction}
          >
            {affirmativeText}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};

export default AlertDialog;
