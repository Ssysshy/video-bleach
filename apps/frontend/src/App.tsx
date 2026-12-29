import { type ReactElement } from "react";
import {
  AudioOutlined,
  SettingOutlined,
  UserOutlined,
  VideoCameraOutlined,
} from "@ant-design/icons";
import { BrowserRouter, Navigate, NavLink, Route, Routes } from "react-router-dom";
import { Workbench } from "./pages/Workbench";
import { Avatars } from "./pages/Avatars";
import { Voices } from "./pages/Voices";
import { Settings } from "./pages/Settings";

export default function App(): ReactElement {
  return (
    <BrowserRouter>
      <div className="studio-shell">
        <header className="studio-header">
          <div className="studio-brand">
            <span className="brand-badge">
              <VideoCameraOutlined />
            </span>
            <span>爆款口播洗稿工作台</span>
          </div>
          <nav className="studio-nav">
            <NavLink
              to="/workbench"
              className={({ isActive }) => `studio-nav-link ${isActive ? "active" : ""}`}
            >
              <VideoCameraOutlined />
              爆款口播制作
            </NavLink>
            <NavLink
              to="/avatars"
              className={({ isActive }) => `studio-nav-link ${isActive ? "active" : ""}`}
            >
              <UserOutlined />
              形象管理
            </NavLink>
            <NavLink
              to="/voices"
              className={({ isActive }) => `studio-nav-link ${isActive ? "active" : ""}`}
            >
              <AudioOutlined />
              音色管理
            </NavLink>
            <NavLink
              to="/settings"
              className={({ isActive }) => `studio-nav-link ${isActive ? "active" : ""}`}
            >
              <SettingOutlined />
              系统配置
            </NavLink>
          </nav>
        </header>

        <main className="studio-main">
          <Routes>
            <Route path="/workbench" element={<Workbench />} />
            <Route path="/avatars" element={<Avatars />} />
            <Route path="/voices" element={<Voices />} />
            <Route path="/settings" element={<Settings />} />
            <Route path="*" element={<Navigate to="/workbench" replace />} />
          </Routes>
        </main>
      </div>
    </BrowserRouter>
  );
}
