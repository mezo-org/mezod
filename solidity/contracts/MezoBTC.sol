// SPDX-License-Identifier: LGPL-3.0

pragma solidity 0.8.29;

import "@openzeppelin/contracts/token/ERC20/extensions/ERC20Permit.sol";
import "@openzeppelin/contracts/access/Ownable2Step.sol";
import "@openzeppelin/contracts/utils/Pausable.sol";

/// @title mezoBTC
/// @notice BTC-backed token. Only minters that the owner approves can mint.
/// @dev The same contract is deployed at the same address on each chain
///      through MezoBTCDeployer. The token does not depend on a specific
///      minter, so the owner can replace the minters on a chain without a
///      change to the token.
///
///      Controls in addition to the MEZO token pattern:
///      - A new minter becomes active only MINTER_DELAY after the owner
///        proposes it. The owner or a pauser can cancel the proposal during
///        the delay. The owner can remove a minter immediately.
///      - Total supply cannot be more than `mintCap`. The cap is zero after
///        deployment, so no mint is possible before the owner sets it.
///      - A pauser or the owner can pause minting. Only the owner can
///        unpause. The pause has no effect on transfers and burns.
///      - The owner cannot renounce the ownership.
contract MezoBTC is ERC20Permit, Ownable2Step, Pausable {
    /// @notice Time between the proposal and the activation of a minter.
    uint256 public constant MINTER_DELAY = 5 days;

    mapping(address => bool) public minters;
    mapping(address => bool) public burners;
    mapping(address => bool) public pausers;

    /// @notice Earliest activation time of each proposed minter.
    /// @dev Zero means that no proposal exists for the address.
    mapping(address => uint256) public minterActivationTime;

    /// @notice Maximum total supply.
    uint256 public mintCap;

    event MinterProposed(address indexed minter, uint256 activationTime);
    event MinterProposalCancelled(address indexed minter);
    event MinterSet(address indexed minter, bool state);
    event BurnerSet(address indexed burner, bool state);
    event PauserSet(address indexed pauser, bool state);
    event MintCapSet(uint256 mintCap);

    error NotMinter();
    error NotBurner();
    error NotPauserOrOwner();
    error RenounceOwnershipDisabled();
    error ZeroAddress();
    error AlreadyMinter(address minter);
    error MinterProposalExists(address minter);
    error NoMinterProposal(address minter);
    error MinterDelayNotElapsed(address minter, uint256 activationTime);
    error MintCapExceeded(uint256 totalSupplyAfterMint, uint256 mintCap);

    constructor()
        ERC20("mezoBTC", "mezoBTC")
        ERC20Permit("mezoBTC")
        Ownable(_msgSender())
    {}

    /// @notice Mints `amount` to `account`.
    /// @dev Only an active minter can call it, when minting is not paused.
    function mint(address account, uint256 amount) external whenNotPaused {
        if (!minters[_msgSender()]) {
            revert NotMinter();
        }

        uint256 totalSupplyAfterMint = totalSupply() + amount;
        if (totalSupplyAfterMint > mintCap) {
            revert MintCapExceeded(totalSupplyAfterMint, mintCap);
        }

        _mint(account, amount);
    }

    /// @notice Burns `amount` from the balance of the caller.
    /// @dev Only a burner can call it. The pause has no effect on burns.
    ///      To burn the tokens of a holder, a burner first pulls them with
    ///      `transferFrom`.
    function burn(uint256 amount) external {
        if (!burners[_msgSender()]) {
            revert NotBurner();
        }
        _burn(_msgSender(), amount);
    }

    /// @notice Starts the delay for a new minter.
    function proposeMinter(address minter) external onlyOwner {
        if (minter == address(0)) {
            revert ZeroAddress();
        }
        if (minters[minter]) {
            revert AlreadyMinter(minter);
        }
        if (minterActivationTime[minter] != 0) {
            revert MinterProposalExists(minter);
        }

        uint256 activationTime = block.timestamp + MINTER_DELAY;
        minterActivationTime[minter] = activationTime;
        emit MinterProposed(minter, activationTime);
    }

    /// @notice Cancels a minter proposal.
    /// @dev The owner or a pauser can call it. Thus a pauser can stop a bad
    ///      proposal during the delay, also if the owner is compromised.
    function cancelMinterProposal(address minter) external {
        if (!pausers[_msgSender()] && _msgSender() != owner()) {
            revert NotPauserOrOwner();
        }
        if (minterActivationTime[minter] == 0) {
            revert NoMinterProposal(minter);
        }

        delete minterActivationTime[minter];
        emit MinterProposalCancelled(minter);
    }

    /// @notice Activates a proposed minter after MINTER_DELAY.
    function activateMinter(address minter) external onlyOwner {
        uint256 activationTime = minterActivationTime[minter];
        if (activationTime == 0) {
            revert NoMinterProposal(minter);
        }
        if (block.timestamp < activationTime) {
            revert MinterDelayNotElapsed(minter, activationTime);
        }

        delete minterActivationTime[minter];
        minters[minter] = true;
        emit MinterSet(minter, true);
    }

    /// @notice Removes a minter immediately. Also cancels a pending
    ///         proposal for the same address.
    function removeMinter(address minter) external onlyOwner {
        if (minterActivationTime[minter] != 0) {
            delete minterActivationTime[minter];
            emit MinterProposalCancelled(minter);
        }

        minters[minter] = false;
        emit MinterSet(minter, false);
    }

    /// @notice Adds or removes a burner. A burner can burn only its own
    ///         balance, so this change has no delay.
    function setBurner(address burner, bool state) external onlyOwner {
        burners[burner] = state;
        emit BurnerSet(burner, state);
    }

    /// @notice Adds or removes a pauser.
    function setPauser(address pauser, bool state) external onlyOwner {
        pausers[pauser] = state;
        emit PauserSet(pauser, state);
    }

    /// @notice Sets the maximum total supply.
    /// @dev A cap below the current total supply stops all minting. It does
    ///      not change existing balances.
    function setMintCap(uint256 newMintCap) external onlyOwner {
        mintCap = newMintCap;
        emit MintCapSet(newMintCap);
    }

    /// @notice Pauses minting.
    function pause() external {
        if (!pausers[_msgSender()] && _msgSender() != owner()) {
            revert NotPauserOrOwner();
        }
        _pause();
    }

    /// @notice Unpauses minting.
    function unpause() external onlyOwner {
        _unpause();
    }

    /// @notice Always reverts. Without an owner, nobody could unpause,
    ///         change the cap or remove a minter.
    function renounceOwnership() public view override onlyOwner {
        revert RenounceOwnershipDisabled();
    }
}
