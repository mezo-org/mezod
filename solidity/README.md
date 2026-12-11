# Mezod Contracts

This directory contains Solidity smart contracts being inherent components of native
features provided by the Mezod chain client.

## Mainnet contracts

| Token Name | Mezo Address | Ethereum Address |
|------------|--------------|------------------|
| mcbBTC | 0x6a7CD8E1384d49f502b4A4CE9aC9eb320835c5d7 | 0xcbB7C0000aB88B473b1f5aFd9ef808440eed33Bf |
| mDAI | 0x1531b6e3d51BF80f634957dF81A990B92dA4b154 | 0x6B175474E89094C44Da98b954EedeAC495271d0F |
| mFBTC | 0x812fcC0Bb8C207Fd8D6165a7a1173037F43B2dB8 | 0xC96dE26018A54D51c097160568752c4E3BD6C364 |
| mSolvBTC | 0xa10aD2570ea7b93d19fDae6Bd7189fF4929Bc747 | 0x7A56E1C57C7475CCf742a1832B028F0456652F97 |
| mswBTC | 0x29fA8F46CBB9562b87773c8f50a7F9F27178261c | 0x8DB2350D78aBc13f5673A411D4700BCF87864dDE |
| mT | 0xaaC423eDC4E3ee9ef81517e8093d52737165b71F | 0xCdF7028ceAB81fA0C6971208e83fa7872994beE5 |
| mUSDC | 0x04671C72Aab5AC02A03c1098314b1BB6B560c197 | 0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48 |
| mUSDe | 0xdf6542260a9F768f07030E4895083F804241F4C4 | 0x4c9EDD5852cd905f086C759E8383e09bff1E68B3 |
| mUSDT | 0xeB5a5d39dE4Ea42C2Aa6A57EcA2894376683bB8E | 0xdAC17F958D2ee523a2206206994597C13D831ec7 |
| mxSolvBTC | 0xdF708431162Ba247dDaE362D2c919e0fbAfcf9DE | 0xd9D920AA40f578ab794426F5C90F6C731D159DEf |  

## Testnet contracts

| Token Name | Mezo Address | Ethereum Sepolia Address |
|------------|--------------|-------------------------|
| mcbBTC | 0x2278CAAE0009E8a325a346feA573eF23C5756DbF | 0x50ea58658f2139766Bc80694f30005413997E743 |
| mDAI | 0x367c502008004dCc0c08a55aD46670248EA9Ab76 | 0x20fAeA18B6a1D0FCDBCcFfFe3d164314744baF30 |
| mFBTC | 0x88aa5b66211177b499206968a4ab5E44635D3533 | 0x26aD7515F34e9B15ba5827302433d33FC5004D16 |
| mSolvBTC | 0xCE7b4CfA6060Fd4B8d5E200CE3F3144E3036E3D2 | 0x39AB795D11FCC6CE1c340fbDc308cF1D42ca8f86 |
| mswBTC | 0x438e2A4D97916DBF86882a17b4Eb5b71E73988d9 | 0x2EE9f779850c8a31c7d77Af0B8d0c91AF2Ea25fB |
| mT | 0xdd8Bf5ACa0579bEE7e6cd20AC7683E279a5f7d48 | 0x46abDF5aD1726ba700794539C3dB8fE591854729 |
| mUSDC | 0xe1a26db653708A2AD8F824E92Db9852410e33A59 | 0x2dEe9e2ac7c361aB50C5D19111D2B60743C9E9b3 |
| mUSDe | 0x32BE1eAb30cCF66779CB67B92cD275F25870A925 | 0x07FcF6368d34D430aAFDc64435517842775fbF1B |
| mUSDT | 0x629320719a6190bd145C277226fd45e7648F950A | 0x5d211217D8311E2dEe17aE3F06Ce473922D1a7a4 |
| mxSolvBTC | 0x65C0E37Ca0422dA868800C137c8E62D50f0b2Fc4 | N/A |

## mezoBTC

`MezoBTC.sol` is a BTC-backed ERC-20. Only minters that the owner approves
can mint it. The token does not depend on a specific minter, so the owner can
replace the minters on a chain without a change to the token.
`MezoBTCDeployer.sol` deploys the token at the same address on each chain
through CREATE2.

The token uses the minter and burner lists of `MEZO.sol`, with these
additional controls:

- **Minter delay.** The owner calls `proposeMinter`. After `MINTER_DELAY`
  (5 days), the owner calls `activateMinter`. During the delay, the owner or
  a pauser can call `cancelMinterProposal`. `removeMinter` has no delay, and
  it also cancels a pending proposal for the same address.
- **Mint cap.** Total supply cannot be more than `mintCap`. The cap is zero
  after deployment.
- **Pause.** A pauser or the owner can pause minting. Only the owner can
  unpause. The pause has no effect on transfers and burns.
- **Ownership.** The ownership transfer has two steps. `renounceOwnership`
  always reverts.
- **Burn.** A burner can burn only its own balance with `burn(amount)`. To
  burn the tokens of a holder, a burner first pulls them with
  `transferFrom`.

After `deployToken`, the governance must:

1. Accept the ownership.
2. Set the mint cap.
3. Set the burners and the pausers.
4. Propose the minters, and activate them after the delay.

Deploy with the `MezoBTCDeployer` and `MezoBTC` tags. The token is not
deployed yet.
