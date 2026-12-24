// Browser transport for the portable Linux build.
const token = location.hash.slice(1) || sessionStorage.getItem('RouteVPN');
history.replaceState(null, '', '/');
if (!token || !/^[a-f0-9]{48}$/.test(token)) {
    document.body.textContent = '[[i18n:Запустите RouteVPN ещё раз, чтобы открыть панель управления.:i18n]]';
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
    if (!response.ok) throw new Error('[[i18n:Откройте RouteVPN заново.:i18n]]');
    return response.text();
};
$('quit').onclick = async () => {
    if (state?.Status !== 'off' && !confirm('[[i18n:Отключить VPN и выйти из RouteVPN?:i18n]]')) return;
    try {
        await window.routeRequest(JSON.stringify({Token:token, Action:'quit'}));
        sessionStorage.removeItem('RouteVPN');
        inFlight = true;
        document.body.textContent = '[[i18n:RouteVPN закрыт. Вкладку можно закрыть.:i18n]]';
    } catch (error) { warn(error); }
};
