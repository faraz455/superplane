import { toast } from "sonner";

/**
 * Show a standardized error toast notification
 * @param message - The error message to display
 */
export const showErrorToast = (message: string): void => {
  toast.error(message);
};

/**
 * Show a standardized success toast notification
 * @param message - The success message to display
 * @param options.action - Button for the next step
 */
export const showSuccessToast = (
  message: string,
  options?: { action?: { label: string; onClick: () => void } },
): void => {
  toast.success(message, options);
};

/**
 * Show a standardized informational toast notification (non-error, non-success)
 * @param message - The message to display
 * @param options.id - Reuse one toast for repeated messages
 */
export const showInfoToast = (message: string, options?: { id?: string }): void => {
  toast.info(message, options);
};
