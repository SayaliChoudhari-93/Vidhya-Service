import { Navigate, Route, Routes, useLocation } from "react-router-dom";
import { Shell } from "./components/Shell";
import { Spinner, ToastProvider } from "./components/ui";
import { NamesProvider } from "./names";
import { ForgotPassword, Login, SetPassword } from "./pages/Auth";
import { PageView } from "./pages/PageView";
import { useSession } from "./session";

export function App() {
  const s = useSession();
  const loc = useLocation();
  if (!s.ready) return <Spinner label="Opening Vidhya" />;
  if (!s.user) {
    return (
      <Routes>
        <Route path="/forgot-password" element={<ForgotPassword />} />
        <Route path="/reset-password" element={<SetPassword />} />
        <Route path="/accept-invite" element={<SetPassword invite />} />
        <Route path="*" element={<Login />} />
      </Routes>
    );
  }
  // A role that must use two-factor sign-in sets it up before anything else.
  if (s.mfaSetupRequired && !loc.pathname.startsWith("/account/account/two-factor")) return <Navigate to="/account/account/two-factor" replace />;
  return (
    <NamesProvider><ToastProvider><Shell>
      <Routes>
        <Route path="/" element={<PageView />} />
        <Route path="/:section/:page" element={<PageView />} />
        <Route path="/:section/:page/:tab" element={<PageView />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Routes>
    </Shell></ToastProvider></NamesProvider>
  );
}
