import React, { useMemo } from 'react';
import { encodeQR } from '../utils/qrcode';

interface Props {
  value: string;
  size?: number;
}

export const QrCodeSvg: React.FC<Props> = ({ value, size = 220 }) => {
  const matrix = useMemo(() => {
    try {
      return encodeQR(value);
    } catch {
      return null;
    }
  }, [value]);

  if (!matrix) {
    return null;
  }

  const n = matrix.length;
  const quiet = 3;
  const viewSize = n + quiet * 2;
  const paths: string[] = [];

  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      if (matrix[r][c]) {
        paths.push(`M${c + quiet},${r + quiet}h1v1h-1z`);
      }
    }
  }

  return (
    <div
      style={{
        display: 'inline-flex',
        padding: '12px',
        borderRadius: '14px',
        background: '#ffffff',
        border: '1px solid var(--border)',
        boxShadow: '0 2px 10px rgba(0, 0, 0, 0.06)',
      }}
    >
      <svg
        width={size}
        height={size}
        viewBox={`0 0 ${viewSize} ${viewSize}`}
        shapeRendering="crispEdges"
        role="img"
        aria-label="QR Code"
      >
        <rect width={viewSize} height={viewSize} fill="#ffffff" />
        <path d={paths.join('')} fill="#111827" />
      </svg>
    </div>
  );
};
