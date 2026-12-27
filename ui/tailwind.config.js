/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        navy: { DEFAULT: '#112e40', 700: '#1b4560', 50: '#eef3f6' },
        brand: { DEFAULT: '#087f69', 600: '#066a58', 100: '#d9f0ea', 50: '#eef8f5' },
        mint: '#e6f4f0',
      },
      fontFamily: { sans: ['Inter', 'ui-sans-serif', 'system-ui', '-apple-system', 'Segoe UI', 'sans-serif'] },
      boxShadow: { card: '0 1px 2px rgba(17,46,64,.06), 0 4px 16px rgba(17,46,64,.05)' },
    },
  },
  plugins: [],
}
