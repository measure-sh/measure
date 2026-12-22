"use client";

import React, { useEffect, useRef, useState } from "react";
import { cn } from "../utils/shadcn_utils";
import { SEARCH_DEBOUNCE_MS } from "../utils/use_debounced_search";
import { Input } from "./input";

interface DebounceTextInputProps {
  className?: string;
  id: string;
  placeholder: string;
  initialValue: string;
  onChange: (input: string) => void;
}

const DebounceTextInput: React.FC<DebounceTextInputProps> = ({
  className,
  id,
  placeholder,
  initialValue,
  onChange,
}) => {
  const [inputValue, setInputValue] = useState(initialValue);
  // Reset the field when the parent passes a new initialValue.
  const [prevInitialValue, setPrevInitialValue] = useState(initialValue);
  if (initialValue !== prevInitialValue) {
    setPrevInitialValue(initialValue);
    setInputValue(initialValue);
  }

  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // Cancel the pending timer when initialValue changes and resets the field,
  // or when the component unmounts, so the old text is not reported.
  useEffect(() => () => clearTimeout(timer.current), [initialValue]);

  const handleInputChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    const text = event.target.value;
    setInputValue(text);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => onChange(text), SEARCH_DEBOUNCE_MS);
  };

  return (
    <Input
      id={id}
      type="text"
      placeholder={placeholder}
      className={cn("w-full font-body", className)}
      value={inputValue}
      onChange={handleInputChange}
    />
  );
};

export default DebounceTextInput;
