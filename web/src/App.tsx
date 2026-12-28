import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { ThemeProvider } from "@/lib/theme";
import { ToastProvider } from "@/components/Toast";
import { AppLayout } from "@/components/AppLayout";
import { ChatPage } from "@/pages/ChatPage";
import { KBListPage } from "@/pages/KBListPage";
import { KBDetailPage } from "@/pages/KBDetailPage";
import { SettingsPage } from "@/pages/SettingsPage";

export function App() {
  return (
    <ThemeProvider>
      <ToastProvider>
        <BrowserRouter>
          <AppLayout>
            <Routes>
              <Route path="/chat" element={<ChatPage />} />
              <Route path="/kb" element={<KBListPage />} />
              <Route path="/kb/:kbId" element={<KBDetailPage />} />
              <Route path="/settings" element={<SettingsPage />} />
              <Route path="*" element={<Navigate to="/chat" replace />} />
            </Routes>
          </AppLayout>
        </BrowserRouter>
      </ToastProvider>
    </ThemeProvider>
  );
}
