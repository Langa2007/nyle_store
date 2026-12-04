'use client';

import { useEffect, useRef } from 'react';
import { useRouter } from 'next/navigation';
import { getSession, signIn, useSession } from 'next-auth/react';
import { authenticateGoogleToken } from '@/lib/googleAuth';

const GOOGLE_CLIENT_ID =
  process.env.NEXT_PUBLIC_GOOGLE_CLIENT_ID ||
  '766373716111-naoh8vma3on54nnhtlolhr2orae6q14v.apps.googleusercontent.com';

async function waitForSession() {
  for (let attempt = 0; attempt < 5; attempt += 1) {
    const session = await getSession();
    if (session?.user) return session;
    await new Promise((resolve) => setTimeout(resolve, 250 * (attempt + 1)));
  }
  return null;
}

export default function GoogleOneTap() {
  const { status, update } = useSession();
  const router = useRouter();
  const initializedRef = useRef(false);

  useEffect(() => {
    if (
      status === 'authenticated' ||
      typeof window === 'undefined' ||
      initializedRef.current
    ) {
      return;
    }

    const handleCredentialResponse = async (response) => {
      try {
        await authenticateGoogleToken(response.credential);

        const result = await signIn('google-id-token', {
          id_token: response.credential,
          redirect: false,
        });

        if (result?.error) throw new Error(result.error);

        // Wait for the session to be fully established before refreshing
        await waitForSession();
        // Trigger NextAuth to re-read the JWT cookie on the client side
        await update();
        // Soft refresh — re-renders server components without a full page reload
        router.refresh();
      } catch (error) {
        console.error('[Nyle Store] One Tap error:', error);
      }
    };

    const initializeOneTap = () => {
      if (!window.google) return;
      
      initializedRef.current = true;
      window.google.accounts.id.initialize({
        client_id: GOOGLE_CLIENT_ID,
        callback: handleCredentialResponse,
        itp_support: true,
        use_fedcm_for_prompt: true,
        auto_select: true,
        cancel_on_tap_outside: true,
      });

      window.google.accounts.id.prompt((notification) => {
        if (notification.isNotDisplayed()) {
          console.log('[Nyle Store] One Tap not displayed:', notification.getNotDisplayedReason());
        } else if (notification.isSkippedMoment()) {
          console.log('[Nyle Store] One Tap skipped:', notification.getSkippedReason());
        } else if (notification.isDismissedMoment()) {
          console.log('[Nyle Store] One Tap dismissed:', notification.getDismissedReason());
        }
      });
    };

    if (window.google) {
      initializeOneTap();
    } else {
      // Wait for the script to load if it's not ready yet
      const interval = setInterval(() => {
        if (window.google) {
          clearInterval(interval);
          initializeOneTap();
        }
      }, 100);
      return () => clearInterval(interval);
    }
  }, [status, router, update]);

  return null; // This component doesn't render anything visible
}
