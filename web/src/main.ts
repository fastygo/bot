import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';

const theme = localStorage.getItem('theme');
if (theme === 'dark' || (!theme && matchMedia('(prefers-color-scheme: dark)').matches)) document.documentElement.classList.add('dark');

export default mount(App, { target: document.getElementById('app')! });
