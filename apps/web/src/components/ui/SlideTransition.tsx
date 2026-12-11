'use client';

import React, { useEffect, useRef } from 'react';
import { cn } from '@/lib/utils';

export type SlideDirection = 'forward' | 'backward';

/**
 * Renders directional horizontal slide transitions between views/steps (like X / Twitter Premium sheets),
 * skipping animation on initial mount while gliding smoothly whenever `stepKey` changes.
 */
export function SlideTransition({
  stepKey,
  direction = 'forward',
  className,
  children
}: {
  stepKey: string | number;
  direction?: SlideDirection;
  className?: string;
  children: React.ReactNode;
}) {
  const prevKeyRef = useRef<string | number>(stepKey);
  const hasNavigatedRef = useRef(false);

  if (prevKeyRef.current !== stepKey) {
    hasNavigatedRef.current = true;
    prevKeyRef.current = stepKey;
  }

  useEffect(() => {
    prevKeyRef.current = stepKey;
  }, [stepKey]);

  const animClass = hasNavigatedRef.current
    ? direction === 'backward'
      ? 'animate-slide-backward'
      : 'animate-slide-forward'
    : '';

  return (
    <div className="overflow-x-hidden">
      <div key={stepKey} className={cn(animClass, className)}>
        {children}
      </div>
    </div>
  );
}
