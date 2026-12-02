function clientCommandText(stored) {
    const entities = {'&amp;': '&', '&lt;': '<', '&gt;': '>', '&#34;': '"', '&#39;': "'"};
    return stored.replace(/&(?:amp|lt|gt|#34|#39);/g, entity => entities[entity]);
}

function quickClientCommand(client, address, tls) {
    const value = ['nps:' + clientCommandText(client.Remark), address, clientCommandText(client.VerifyKey), tls].join('|');
    return btoa(unescape(encodeURIComponent(value)));
}
