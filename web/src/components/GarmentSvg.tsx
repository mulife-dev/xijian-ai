import React from 'react';

export const GarmentSvg: React.FC<{ spuId: string }> = ({ spuId }) => {
  switch (spuId) {
    case 'SPU-01':
      return (
        <svg viewBox="0 0 120 144" className="w-full h-full block" xmlns="http://www.w3.org/2000/svg">
          <rect width="120" height="144" fill="#F5F3EE" />
          <path d="M44 20 L60 28 L76 20 L84 42 L74 48 L72 60 L92 128 L28 128 L48 60 L46 48 L36 42 Z" fill="#1E1E22" />
          <path d="M51 20 L60 28 L69 20 L66 15 L54 15 Z" fill="#111114" />
          <line x1="60" y1="28" x2="60" y2="56" stroke="#3F3F46" strokeWidth="1.5" />
          <circle cx="60" cy="36" r="3.6" fill="#E5C07B" stroke="#92400E" strokeWidth="1" />
        </svg>
      );
    case 'SPU-02':
      return (
        <svg viewBox="0 0 120 144" className="w-full h-full block" xmlns="http://www.w3.org/2000/svg">
          <rect width="120" height="144" fill="#F5F3EE" />
          <path d="M44 19 L60 44 L76 19 L84 42 L74 48 L72 60 L92 128 L69 128 L68 96 L65 128 L28 128 L48 60 L46 48 L36 42 Z" fill="#232329" />
          <path d="M46 19 L60 43 L74 19" fill="#F5F3EE" />
          <path d="M68 96 L71 128" stroke="#F5F3EE" strokeWidth="3" />
        </svg>
      );
    case 'SPU-03':
      return (
        <svg viewBox="0 0 120 144" className="w-full h-full block" xmlns="http://www.w3.org/2000/svg">
          <rect width="120" height="144" fill="#EEF2F6" />
          <path d="M38 24 L82 24 L98 78 L84 82 L76 54 L76 116 L44 116 L44 54 L36 82 L22 78 Z" fill="#EFEAE0" stroke="#D1C7B7" strokeWidth="2" />
          <line x1="60" y1="24" x2="60" y2="116" stroke="#C7BBA6" strokeWidth="1.6" />
          <circle cx="60" cy="44" r="2.2" fill="#8C7A6B" />
          <circle cx="60" cy="64" r="2.2" fill="#8C7A6B" />
          <circle cx="60" cy="84" r="2.2" fill="#8C7A6B" />
        </svg>
      );
    case 'SPU-04':
      return (
        <svg viewBox="0 0 120 144" className="w-full h-full block" xmlns="http://www.w3.org/2000/svg">
          <rect width="120" height="144" fill="#F3F4F6" />
          <path d="M38 22 L82 22 L88 124 L65 124 L60 66 L55 124 L32 124 Z" fill="#6F8BA4" />
          <rect x="38" y="22" width="44" height="10" fill="#5A758E" />
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 120 144" className="w-full h-full block" xmlns="http://www.w3.org/2000/svg">
          <rect width="120" height="144" fill="#F7F2EC" />
          <path d="M42 20 L78 20 L95 72 L82 76 L75 50 L84 124 L36 124 L45 50 L38 76 L25 72 Z" fill="#B57448" />
          <path d="M42 20 L60 44 L78 20" fill="#8C532E" />
          <rect x="39" y="64" width="42" height="7" rx="2" fill="#8C532E" />
        </svg>
      );
  }
};
