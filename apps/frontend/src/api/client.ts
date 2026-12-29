interface Envelope<T> {
  code: number;
  data: T;
  message: string;
}

export class ApiError extends Error {
  public constructor(
    public readonly status: number,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`/api/v1${path}`, {
    ...init,
    credentials: "same-origin",
    headers: {
      ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...init?.headers,
    },
  });
  const payload = (await response.json().catch(() => null)) as Envelope<T> | null;
  if (!response.ok || !payload || payload.code !== 0) {
    throw new ApiError(
      response.status,
      payload?.message || `请求失败（HTTP ${response.status}）`,
    );
  }
  return payload.data;
}

export function write<T>(
  path: string,
  data?: unknown,
  method: "POST" | "PUT" | "DELETE" = "POST",
): Promise<T> {
  return request<T>(path, {
    method,
    body: data === undefined ? undefined : JSON.stringify(data),
  });
}

export function upload<T>(path: string, formData: FormData): Promise<T> {
  return request<T>(path, {
    method: "POST",
    body: formData,
  });
}

export function errorText(error: unknown): string {
  return error instanceof Error ? error.message : "操作失败，请稍后重试";
}
