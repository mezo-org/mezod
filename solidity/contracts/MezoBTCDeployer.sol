// SPDX-License-Identifier: GPL-3.0

pragma solidity 0.8.29;

import "./MezoBTC.sol";

/// @title Cross-chain mezoBTC Deployer
/// @notice MezoBTCDeployer deploys the mezoBTC token at the same address on
///         each EVM chain. Deploy the MezoBTCDeployer itself through the
///         EIP-2470 singleton factory.
/// @dev Based on MEZODeployer.
contract MezoBTCDeployer {
    bytes32 public constant SALT = keccak256("mezoBTC");

    /// @notice The governance address that receives the control of the token.
    /// @dev This is the same multisig that controls the protocol parameters
    ///      of the chain.
    address public constant GOVERNANCE =
        0x98D8899c3030741925BE630C710A98B57F397C7a;

    /// @notice The address of the deployed mezoBTC token contract.
    /// @dev Zero address before the deployment.
    address public token;

    event TokenDeployed(address token);

    error TokenAlreadyDeployed();

    /// @notice Deploys the mezoBTC token through CREATE2 and starts the
    ///         2-step ownership transfer to the governance.
    /// @dev IMPORTANT NOTES:
    ///      - Any address can call this method.
    ///      - The first owner of the token is this deployer contract.
    ///      - The token has no minters, burners or pausers, and its mint cap
    ///        is zero.
    ///      - The governance must accept the ownership.
    ///      - The governance must then set the mint cap, the burners and the
    ///        pausers, and propose and activate the minters.
    function deployToken() external {
        if (token != address(0)) {
            revert TokenAlreadyDeployed();
        }

        token = address(new MezoBTC{salt: SALT}());

        emit TokenDeployed(token);

        MezoBTC(token).transferOwnership(GOVERNANCE);
    }
}
