// Browser transport for the portable Linux build.
const token = location.hash.slice(1) || sessionStorage.getItem('RouteVPN');
history.replaceState(null, '', '/');
if (!token || !/^[a-f0-9]{48}$/.test(token)) {
    document.body.textContent = 'Запустите RouteVPN ещё раз, чтобы открыть панель управления.';
    throw new Error('RouteVPN session required');
}
sessionStorage.setItem('RouteVPN',token);
window.routeRequest = async payload => {
    const response = await fetch('/request', {
        method:'POST',
        credentials:'omit',
        headers:{'Content-Type':'application/json','X-RouteVPN':token},
        body:payload
    });
    if (!response.ok) throw new Error('Откройте RouteVPN заново.');
    return response.text();
};
$('quit').onclick = async () => {
    if (state?.Status !== 'off' && !confirm('Отключить VPN и выйти из RouteVPN?')) return;
    try {
        await window.routeRequest(JSON.stringify({Token:token, Action:'quit'}));
        sessionStorage.removeItem('RouteVPN');
        inFlight = true;
        document.body.textContent = 'RouteVPN закрыт. Вкладку можно закрыть.';
    } catch (error) { warn(error); }
};
