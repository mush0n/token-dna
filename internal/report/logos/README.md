# BSC logo sources

The report embeds PNG and JPEG files by lowercase contract address on BNB Smart Chain. Unknown addresses receive an initial even when their symbols match a known token. Logos are visual labels only.

- BIB comes from the [CoinGecko BIB image](https://coin-images.coingecko.com/coins/images/39063/large/1000050721.jpg?1720171386) listed in [GeckoTerminal contract metadata](https://api.geckoterminal.com/api/v2/networks/bsc/tokens/0x3cb20d96e866d128bc469a6e66505d46d7f9baba).
- WBNB, USDT, USDC, BUSD, FDUSD and CAKE use the chain 56 logo URLs in the [PancakeSwap extended token list](https://tokens.pancakeswap.finance/pancakeswap-extended.json).

To add a token, verify the contract and asset source, save the logo as a lowercase 0x address with a .png or .jpg extension, document the source here and rebuild. Images are bundled at compile time. Viewing a report sends no requests to the image providers.
