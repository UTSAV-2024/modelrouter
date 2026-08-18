/** @type {import('tailwindcss').Config} */
module.exports = {
  content: ['./app/**/*.{js,ts,jsx,tsx}', './lib/**/*.{js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        bg: '#0b0d12',
        panel: '#12151c',
        panel2: '#181c26',
        border: '#232838',
        text: '#e7eaf3',
        muted: '#8b93a7',
        accent: '#7c9eff',
        accent2: '#8ff0d0',
        cheap: '#8ff0d0',
        expensive: '#ffb37c',
        local: '#c8a8ff',
      },
      fontFamily: {
        mono: ['SFMono-Regular', 'Consolas', 'Liberation Mono', 'Menlo', 'monospace'],
      },
    },
  },
  plugins: [],
};
